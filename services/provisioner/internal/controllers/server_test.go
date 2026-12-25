package controllers

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

func fixture(t *testing.T, h http.HandlerFunc) *Server {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	c := &data.Client{Base: ts.URL}
	return &Server{
		Clients: &data.Clients{
			SDX:     c,
			APS:     c,
			Feed:    c,
			Gateway: map[string]*data.Client{"dev": c},
			Envs: map[string]data.Environment{
				"dev": {
					CA:       ts.URL,
					Edge:     ts.URL,
					Public:   ts.URL,
					Override: "ABC.DEF.edge",
					Exchange: "exchange",
					Endpoint: ts.URL + "/token",
					Issuers:  []string{ts.URL},
				},
			},
		},
	}
}

func request(t *testing.T, h http.Handler, method, path string, m M, token string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(m)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPartner(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keys" {
			json.NewEncoder(w).
				Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k", Algorithm: "RS256"}}})
			return
		}
		io.WriteString(
			w,
			`[{"name":"other","environment":"prod"},{"name":"svc","environment":"dev","subsystem":{"clientId":"app","name":"test"},"operations":[{"scopes":[{"name":"read"},{"name":"read"}]}]}]`,
		)
	})
	t.Setenv("NODE_ENV", "test")
	t.Setenv("PARTNER_JWT_ISSUER", "issuer")
	t.Setenv("PARTNER_JWT_AUDIENCE", "partner")
	t.Setenv("PARTNER_JWT_JWKS_URL", s.SDX.Base+"/keys")
	t.Setenv("PARTNER_JWT_REQUIRED_SCOPE", "access")
	h, err := s.Handler(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: key},
		new(jose.SignerOptions).WithHeader("kid", "k"),
	)
	for _, tc := range []struct {
		scope, aud string
		status     int
	}{{"", "partner", 403}, {"access", "wrong", 401}, {"access", "partner", 200}} {
		token, err := jwt.Signed(signer).
			Claims(M{"sub": "user", "aud": tc.aud, "iss": "issuer", "iat": time.Now().Unix(), "exp": time.Now().Unix() + 60, "scope": tc.scope}).
			Serialize()
		if err != nil {
			t.Fatal(err)
		}
		w := request(t, h, "GET", "/v1/resource-servers?environment=dev", nil, token)
		if w.Code != tc.status ||
			w.Code == 200 &&
				(strings.Contains(w.Body.String(), "other") || strings.Count(w.Body.String(), "read") != 1) {
			t.Fatal(w.Code, w.Body)
		}
		if w = request(t, h, "DELETE", "/v1/gateways/g", nil, token); w.Code == 200 {
			t.Fatal("internal route exposed")
		}
	}
	if w := request(t, h, "GET", "/v1/resource-servers", nil, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	t.Setenv("NODE_ENV", "production")
	if _, err = s.Handler(t.Context(), true); err == nil {
		t.Fatal("insecure JWKS accepted")
	}
}

func TestCedar(t *testing.T) {
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"name":"read","services":[{"environment":"dev"}]}]`)
	})
	ctx := t.Context()
	svc := M{"environment": "dev", "subsystem": M{"clientId": "provider", "privacyZone": "public"}}
	for _, version := range []string{r0, r1} {
		m, err := s.baseline(ctx, version, svc)
		if err != nil {
			t.Fatal(err)
		}
		m["policyVersion"] = version
		m["clientId"] = "client"
		m["serviceId"] = "service"
		m["environment"] = "dev"
		m["isApproved"] = true
		m["requesterDetails"] = M{"scopes": []any{"read"}, "service": svc["subsystem"]}
		if err = s.authorize(ctx, m, svc, "apply"); err != nil {
			t.Fatal(version, err)
		}
		if version == r1 {
			m["isApproved"] = false
			if err = s.authorize(ctx, m, svc, "apply"); err == nil {
				t.Fatal("unapproved R1 accepted")
			}
			m["isApproved"] = true
			obj(obj(obj(patterns(m, "client")[consumer])["upgrades"])["token"])["consumerMatch"] = false
			if err = s.authorize(ctx, m, svc, "apply"); err == nil {
				t.Fatal("tampered token accepted")
			}
		} else {
			m["environment"] = "prod"
			if err = s.authorize(ctx, m, M{"environment": "prod"}, "apply"); err == nil {
				t.Fatal("R0 production accepted")
			}
		}
	}
}

func TestInternalRoutes(t *testing.T) {
	deleted := false
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/namespaces/g/resources":
			io.WriteString(w, `[{"entity_id":"x"}]`)
		case "/organizations/o/runtime-groups":
			if r.URL.Query().Get("filter") != "owned" {
				t.Error("expected owned")
			}
			io.WriteString(
				w,
				`[{"name":"rg","environment":"dev","host":"edge","sdxEndpoint":"https://sdx.example:443","consumerEndpoint":"https://client","gatewayId":"gw"}]`,
			)
		case "/tokens":
			var v M
			json.NewDecoder(r.Body).Decode(&v)
			if !same(v["san"], []string{"edge", "sdx.example"}) || v["subject"] != "edge" {
				t.Error(v)
			}
			io.WriteString(w, `{"token":"ok","extra":true}`)
		case "/gateways/g":
			deleted = true
		case "/namespaces/g/keys":
			io.WriteString(
				w,
				`{"keys":[{"kid":"k","pem":{"private_key":"hidden"},"jwk":{"d":"hidden","kty":"RSA"}}]}`,
			)
		default:
			t.Errorf("unexpected upstream %s", r.URL)
		}
	})
	h, _ := s.Handler(t.Context(), false)
	if w := request(t, h, "DELETE", "/v1/gateways/g", nil, ""); w.Code != 409 || deleted {
		t.Fatal(w.Code, deleted)
	}
	if w := request(t, h, "GET", "/v1/gateways/g/keys?environment=dev", nil, ""); w.Code != 200 ||
		strings.Contains(w.Body.String(), "hidden") {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(t, h, "POST", "/v1/organizations/o/runtime-groups/rg/environments/dev/cert-token", M{"subject": "untrusted"}, ""); w.Code != 200 ||
		strings.TrimSpace(w.Body.String()) != `{"token":"ok"}` {
		t.Fatal(w.Code, w.Body)
	}
	w := request(
		t,
		h,
		"POST",
		"/v1/patterns/sdx-runtime-group.r1?action=preview",
		M{"parameters": M{"environment": "dev", "organization": "o", "runtimeGroupName": "rg"}},
		"",
	)
	if w.Code != 200 || strings.Count(w.Body.String(), "GatewayService") != 5 {
		t.Fatal(w.Code, w.Body)
	}
}

func TestConnectionStatus(t *testing.T) {
	var states []string
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog/services/s":
			io.WriteString(w, `{"environment":"dev","subsystem":{"organization":{"name":"o"}}}`)
		case "/ConnectionRequest":
			var v M
			json.NewDecoder(r.Body).Decode(&v)
			states = append(states, field(v, "provisionerStatus", "status"))
			if field(v, "provisionerStatus", "operationId") == "" {
				t.Error("missing correlation")
			}
		case "/Activity":
		default:
			t.Error(r.URL)
		}
	})
	h, _ := s.Handler(t.Context(), false)
	input := M{
		"clientId":      "c",
		"serviceId":     "s",
		"environment":   "dev",
		"policyVersion": r0,
		"operationId":   uuid(),
		"isApproved":    true,
	}
	for _, a := range []string{"preview", "diff", "apply", "delete"} {
		w := request(t, h, "POST", "/v1/connections/1?action="+a, input, "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if strings.Join(states, ",") != "pending,provisioned,deprovisioning,deprovisioned" {
		t.Fatal(states)
	}
}

func TestPublicDocumentation(t *testing.T) {
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected upstream: %s", r.URL) })
	t.Setenv("PARTNER_JWT_ISSUER", "https://issuer.example")
	t.Setenv("PARTNER_JWT_AUDIENCE", "aud")
	t.Setenv("PARTNER_JWT_JWKS_URL", "https://issuer.example/keys")
	for _, partner := range []bool{false, true} {
		h, err := s.Handler(t.Context(), partner)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/docs/", "/docs/js/scalar.js", "/docs/openapi.json", "/docs/openapi.yaml"} {
			w := request(t, h, "GET", path, nil, "")
			if w.Code != 200 || w.Body.Len() == 0 {
				t.Fatal(path, w.Code)
			}
		}
		w := request(t, h, "GET", "/docs/openapi.json", nil, "")
		var spec M
		json.Unmarshal(w.Body.Bytes(), &spec)
		if has(obj(spec["paths"]), "/resource-servers") != partner {
			t.Fatal("wrong listener specification")
		}
	}
}

func TestOnboardingReplay(t *testing.T) {
	var task M
	registered := false
	puts := 0
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog/subsystems":
			if registered {
				io.WriteString(
					w,
					`[{"clientId":"sub","integrationClientIds":["i"],"organization":{"name":"org"}}]`,
				)
			} else {
				io.WriteString(w, "[]")
			}
		case "/catalog/services/s":
			io.WriteString(
				w,
				`{"name":"s","environment":"dev","version":"1","subsystem":{"clientId":"server","privacyZone":"public"},"operations":[{"scopes":[{"name":"read"}]}]}`,
			)
		case "/Task":
			json.NewDecoder(r.Body).Decode(&task)
		case "/Task/ref/css-onboarding:i":
			json.NewEncoder(w).Encode([]M{task})
		case "/organizations/org/connections":
			if r.Method == "PUT" {
				puts++
			} else {
				io.WriteString(w, "[]")
			}
		case "/Activity":
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	})
	h, _ := s.Handler(t.Context(), false)
	in := M{
		"requester":     M{"displayName": "Person", "email": "test@example.org"},
		"clientId":      "oauth",
		"policyVersion": r0,
		"privacyZone":   "public",
		"resourceServers": []M{
			{"environment": "dev", "id": "server", "services": []M{{"name": "s", "scopes": []string{"read"}}}},
		},
	}
	b, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
	r.SetPathValue("id", "i")
	if _, err := s.submit(r); err != nil || task["status"] != "pending" {
		t.Fatal(err, task)
	}
	registered = true
	for range 2 {
		w := request(t, h, "POST", "/v1/integrations/i/onboarding/complete", nil, "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if puts != 1 || task["status"] != "processed" {
		t.Fatal(puts, task)
	}
}

func TestKeyRotation(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	existing := keyMaterial{name: "first", kid: "kid1", jwk: jose.JSONWebKey{Key: &key.PublicKey}}
	keys := []keyMaterial{existing}
	if _, _, err := changeKeys(keys, keys, "rotate", "", "", "base", "key"); err == nil {
		t.Fatal("duplicate rotation accepted")
	}
	if _, _, err := changeKeys(keys, nil, "delete", "kid1", "", "base", "key"); err == nil {
		t.Fatal("last key deletion accepted")
	}
	desired, _, err := changeKeys(keys, keys, "add", "", "", "base", "key")
	if err != nil || len(desired) != 1 {
		t.Fatal("add should be idempotent")
	}
	if _, err := readKey(M{"pem": M{"public_key": "not a key"}}); err == nil {
		t.Fatal("malformed material accepted")
	}
}

func TestPeerPatternsAndDispatch(t *testing.T) {
	uploads := 0
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog/subsystems/app":
			io.WriteString(w, `{"name":"app","organization":{"name":"a"}}`)
		case "/organizations/a/clients/app":
			io.WriteString(
				w,
				`{"clientId":"app","gateway":{"id":"client"},"runtimeGroups":[{"environment":"dev","name":"client","host":"consumer","consumerEndpoint":"https://consumer.example"}]}`,
			)
		case "/catalog/services/svc":
			io.WriteString(
				w,
				`{"name":"svc","environment":"dev","subsystem":{"name":"provider","organization":{"name":"b"},"gateway":{"id":"provider"}}}`,
			)
		case "/organizations/b/clients/provider":
			io.WriteString(
				w,
				`{"runtimeGroups":[{"environment":"dev","name":"provider","host":"provider","sdxEndpoint":"https://provider.example"}]}`,
			)
		case "/organizations/b/oas-services/svc":
			io.WriteString(w, `{"upstreamUrl":"https://api.example"}`)
		case "/namespaces/client/gateway", "/namespaces/provider/gateway":
			uploads++
			if r.FormValue("dryRun") != "true" {
				t.Error("not a dry run")
			}
			file, _, err := r.FormFile("configFile")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			raw, _ := io.ReadAll(file)
			if !bytes.Contains(raw, []byte("trust-sign")) || !bytes.Contains(raw, []byte("/sdx/0/svc")) {
				t.Error(string(raw))
			}
			io.WriteString(w, "{}")
		default:
			t.Error(r.URL)
		}
	})
	var sets []resourceSet
	for _, name := range []string{consumer, provider} {
		set, err := s.buildPattern(
			t.Context(),
			name,
			M{"connId": "id", "serviceId": "svc", "clientId": "app", "upgrades": M{"sign": M{}, "verify": M{}}},
			"diff",
		)
		if err != nil {
			t.Fatal(err)
		}
		sets = append(sets, set)
	}
	preview, err := s.process(t.Context(), sets, "dev", "preview")
	if err != nil || len(*preview.Preview) != 3 || uploads != 0 {
		t.Fatal(preview, err)
	}
	result, err := s.process(t.Context(), sets, "dev", "diff")
	if err != nil || result.Applied != 3 || uploads != 2 {
		t.Fatal(result, err)
	}
}
