package controllers

import (
	"gopkg.in/yaml.v3"
	"net/http/httptest"
	"testing"
)

func TestClientCredentialsDiscovery(t *testing.T) {
	const issuer = "https://login.example.org/auth/realms/portal"
	t.Setenv("OIDC_ISSUER", issuer+"/")
	h := Server{}.Handler()
	for _, version := range []string{"/v2", "/v3", "/sdx/v1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/ds/api"+version+"/openapi.yaml", nil))
		var spec struct {
			Components struct {
				SecuritySchemes struct {
					JWT struct {
						Flows struct {
							ClientCredentials struct {
								TokenURL string `yaml:"tokenUrl"`
							} `yaml:"clientCredentials"`
						}
					}
					OpenID struct {
						URL string `yaml:"openIdConnectUrl"`
					}
				} `yaml:"securitySchemes"`
			}
		}
		if err := yaml.Unmarshal(w.Body.Bytes(), &spec); err != nil {
			t.Fatal(err)
		}
		schemes := spec.Components.SecuritySchemes
		if w.Code != 200 || schemes.JWT.Flows.ClientCredentials.TokenURL != issuer+"/protocol/openid-connect/token" || schemes.OpenID.URL != issuer+"/.well-known/openid-configuration" {
			t.Errorf("%s: %d %+v", version, w.Code, schemes)
		}
	}
}
