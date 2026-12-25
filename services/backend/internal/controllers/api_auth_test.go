package controllers

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func TestCLIUserRoutes(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}
	auth := &business.Auth{Client: "portal", CLIClient: "gwa-cli", Verifier: oidc.NewVerifier("issuer", keys, &oidc.Config{SkipClientIDCheck: true})}
	h := Server{Auth: auth}.Handler()
	token := func(client string) string {
		payload, err := json.Marshal(map[string]any{"iss": "issuer", "sub": "user", "preferred_username": "user", "email": "user@example.org", "azp": client, "typ": "Bearer", "exp": time.Now().Add(time.Minute).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		enc := base64.RawURLEncoding.EncodeToString
		raw := enc([]byte(`{"alg":"RS256"}`)) + "." + enc(payload)
		digest := sha256.Sum256([]byte(raw))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return raw + "." + enc(sig)
	}
	cli, portal := token("gwa-cli"), token("portal")
	// Missing filter or body reaches validation only after successful authentication.
	for _, tc := range []struct {
		method, path, authorization, forwarded string
		want                                   int
	}{
		{"GET", "/ds/api/sdx/v1/activity", "Bearer " + cli, "", 422},
		{"GET", "/ds/api/sdx/v1/activity", "", cli, 403},
		{"GET", "/ds/api/sdx/v1/activity", "", portal, 422},
		{"GET", "/ds/api/sdx/v1/activity", "Bearer " + token("other"), portal, 403},
		{"POST", "/ds/api/v3/gateways", "Bearer " + cli, "", 422},
		{"POST", "/ds/api/v3/gateways", "", cli, 401},
		{"POST", "/ds/api/v2/namespaces", "Bearer " + cli, "", 422},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", tc.authorization)
		r.Header.Set("X-Forwarded-Access-Token", tc.forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d: %s", tc.path, w.Code, tc.want, w.Body.String())
		}
	}
}
