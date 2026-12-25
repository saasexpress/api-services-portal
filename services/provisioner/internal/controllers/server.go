package controllers

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/saasexpress/api-services-portal/services/provisioner/docs"
	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

type M = map[string]any

func obj(v any) M         { x, _ := v.(M); return x }
func str(v any) string    { x, _ := v.(string); return x }
func arr(v any) []any     { x, _ := v.([]any); return x }
func esc(s string) string { return url.PathEscape(s) }

type Server struct {
	*data.Clients
}

type problem struct {
	Status int
	Detail string
}

func (p problem) Error() string { return p.Detail }
func bad(s string) error        { return problem{400, s} }
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var p problem
	if !errors.As(err, &p) {
		log.Printf("%s: %v", r.Pattern, err)
		p = problem{502, ""}
	}
	code := strings.ToUpper(strings.ReplaceAll(http.StatusText(p.Status), " ", "_"))
	if p.Status == 500 {
		code = "INTERNAL_ERROR"
	}
	v := M{
		"status":    p.Status,
		"title":     http.StatusText(p.Status),
		"code":      code,
		"type":      "https://errors.sdx.gov.bc.ca/" + strings.ToLower(strings.ReplaceAll(code, "_", "-")),
		"instance":  r.URL.RequestURI(),
		"requestId": rand.Text(),
	}
	if p.Status < 500 {
		v["detail"] = p.Detail
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	json.NewEncoder(w).Encode(v)
}

type handler func(*http.Request) (any, error)

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	v, err := h(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func body(r *http.Request) (M, error) {
	var m M
	dec := json.NewDecoder(r.Body)
	if dec.Decode(&m) != nil || m == nil || dec.Decode(new(any)) != io.EOF {
		return nil, bad("Expected a JSON object")
	}
	return m, nil
}

func (s *Server) Handler(ctx context.Context, partner bool) (http.Handler, error) {
	root := http.NewServeMux()
	api := http.NewServeMux()
	root.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up") })
	name := "internal"
	if partner {
		name = "partner"
		api.Handle("GET /v1/resource-servers", handler(s.catalog))
		api.Handle("GET /v1/integrations/{id}", handler(s.integration))
		api.Handle("GET /v1/integrations/{id}/allowed-services", handler(s.allowed))
		api.Handle("POST /v1/integrations/{id}/access-requests", handler(s.submit))
		auth, err := protect(ctx, api)
		if err != nil {
			return nil, err
		}
		root.Handle("/v1/", auth)
	} else {
		api.Handle("GET /v1/gateways/{gateway}/resources", handler(s.gateway))
		api.Handle("DELETE /v1/gateways/{gateway}", handler(s.gateway))
		api.Handle("GET /v1/gateways/{gateway}/keys", handler(s.keys))
		for _, op := range []string{"csr", "cert-token"} {
			api.Handle("POST /v1/organizations/{org}/runtime-groups/{name}/environments/{env}/"+op, handler(s.runtime))
		}
		api.Handle("POST /v1/connections/validate", handler(s.validate))
		api.Handle("GET /v1/connection-defaults", handler(s.defaults))
		api.Handle("POST /v1/connections/{id}", handler(s.connection))
		api.Handle("POST /v1/patterns/{name}", handler(s.pattern))
		api.Handle("POST /v1/integrations/{id}/onboarding/complete", handler(s.complete))
		root.Handle("/v1/", api)
	}
	api.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fail(w, r, problem{404, "Unknown API operation"}) })
	return root, docs.Register(root, name)
}

func protect(ctx context.Context, next http.Handler) (http.Handler, error) {
	issuer, aud, scope := os.Getenv(
		"PARTNER_JWT_ISSUER",
	), os.Getenv(
		"PARTNER_JWT_AUDIENCE",
	), os.Getenv(
		"PARTNER_JWT_REQUIRED_SCOPE",
	)
	u, err := url.Parse(os.Getenv("PARTNER_JWT_JWKS_URL"))
	local := slices.Contains([]string{"development", "test"}, os.Getenv("NODE_ENV"))
	if issuer == "" || aud == "" || err != nil || u.Host == "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, errors.New("invalid partner JWT configuration")
	}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, &http.Client{Timeout: 10 * time.Second}), u.String())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reject := func() {
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(w, r, problem{401, "A valid bearer token is required"})
		}
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			reject()
			return
		}
		if _, err := jwt.ParseSigned(parts[1], []jose.SignatureAlgorithm{jose.RS256}); err != nil {
			reject()
			return
		}
		raw, err := keys.VerifySignature(r.Context(), parts[1])
		var claims struct {
			jwt.Claims
			Scope string `json:"scope"`
		}
		if err != nil || json.Unmarshal(raw, &claims) != nil || claims.Subject == "" || claims.IssuedAt == nil ||
			claims.Expiry == nil ||
			claims.ValidateWithLeeway(jwt.Expected{Issuer: issuer, AnyAudience: jwt.Audience{aud}, Time: time.Now()}, 0) != nil {
			reject()
			return
		}
		if scope != "" && !slices.Contains(strings.Fields(claims.Scope), scope) {
			fail(w, r, problem{403, "Required partner scope is missing"})
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}
