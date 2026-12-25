package business

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKeycloakVerification(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kid": "local", "kty": "RSA", "use": "sig", "alg": "RS256", "n": enc(key.N.Bytes()), "e": "AQAB"}}})
	}))
	defer jwks.Close()
	a := NewAuth(jwks.URL, jwks.URL, "portal", "gwa-api")
	for _, tc := range []struct {
		issuer, client, kind string
		expires              int64
		ok                   bool
	}{
		{jwks.URL, "portal", "Bearer", 600, true}, {jwks.URL, "other", "Bearer", 600, false}, {jwks.URL, "portal", "ID", 600, false}, {"wrong", "portal", "Bearer", 600, false}, {jwks.URL, "portal", "Bearer", -600, false},
	} {
		claims := map[string]any{"sub": "subject", "iss": tc.issuer, "exp": time.Now().Unix() + tc.expires, "azp": tc.client, "typ": tc.kind, "preferred_username": "user", "identity_provider": "idir", "resource_access": map[string]any{"other": map[string]any{"roles": []string{"aps-admin"}}}}
		payload, _ := json.Marshal(claims)
		raw := enc([]byte(`{"kid":"local","alg":"RS256"}`)) + "." + enc(payload)
		hash := sha256.Sum256([]byte(raw))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
		if err != nil {
			t.Fatal(err)
		}
		u, err := a.Verify(context.Background(), raw+"."+enc(sig))
		if (err == nil) != tc.ok {
			t.Errorf("claims %+v got %v", tc, err)
		}
		if tc.ok && (len(u.Roles) != 2 || u.Roles[0] != "portal-user" || u.Roles[1] != "idir-user") {
			t.Fatal(u.Roles)
		}
	}
}
