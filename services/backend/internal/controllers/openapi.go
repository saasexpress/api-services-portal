package controllers

import (
	"embed"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Keep the dev branch's generated API contracts with the Go binary. The CLI
// follows the service-desc link before logging in with client credentials.
//
//go:embed openapi/*.yaml
var contracts embed.FS

func registerContracts(mux *http.ServeMux) {
	for prefix, name := range map[string]string{"": "v1", "/v2": "v2", "/v3": "v3", "/sdx/v1": "sdx-v1"} {
		raw, err := contracts.ReadFile("openapi/" + name + ".yaml")
		if err != nil {
			panic(err)
		}
		mux.HandleFunc("GET /ds/api"+prefix+"/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
			body := string(raw)
			if name != "v1" {
				issuer := strings.TrimRight(os.Getenv("OIDC_ISSUER"), "/")
				u, err := url.Parse(issuer)
				if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
					failed(w)
					return
				}
				token, _ := json.Marshal(issuer + "/protocol/openid-connect/token")
				discovery, _ := json.Marshal(issuer + "/.well-known/openid-configuration")
				body = strings.NewReplacer("'https://token_endpoint'", string(token), "'https://well_known_endpoint'", string(discovery)).Replace(body)
			}
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write([]byte(body))
		})
	}
}
