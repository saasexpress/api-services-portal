package data

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func TestPrivateKeyJWT(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key.json")
	raw, err := json.Marshal(jose.JSONWebKey{Key: key, KeyID: "test", Algorithm: "RS256"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDX_JWK_PATH", path)
	t.Setenv("NODE_ENV", "test")
	t.Setenv("OAUTH_ALLOW_INSECURE_REQUESTS", "true")
	count := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			count++
			token, err := jwt.ParseSigned(r.FormValue("client_assertion"), []jose.SignatureAlgorithm{jose.RS256})
			var claims jwt.Claims
			if err != nil || token.Claims(&key.PublicKey, &claims) != nil ||
				claims.Validate(
					jwt.Expected{
						Issuer:      "client",
						Subject:     "client",
						AnyAudience: jwt.Audience{"http://" + r.Host + "/token"},
						Time:        time.Now(),
					},
				) != nil {
				t.Error("invalid assertion")
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "expires_in": 300})
			return
		}
		if r.Header.Get("Authorization") != "Bearer access" {
			t.Error("missing token")
		}
	}))
	defer ts.Close()
	c := Client{Base: ts.URL, Prefix: "SDX", TokenURL: ts.URL + "/token", ID: "client"}
	for range 2 {
		if err := c.Do(t.Context(), "GET", "catalog/services", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatal("token was not cached")
	}
	t.Setenv("NODE_ENV", "production")
	c.until = time.Time{}
	if _, err = c.access(t.Context()); err == nil {
		t.Fatal("insecure token endpoint accepted")
	}
}
