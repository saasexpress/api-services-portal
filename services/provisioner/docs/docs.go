// Package docs embeds the two independent OpenAPI contracts.
package docs

import (
	"embed"
	"encoding/json"
	"net/http"

	"gopkg.in/yaml.v3"
)

//go:embed internal.json partner.json index.html reference.js
var files embed.FS

func Register(mux *http.ServeMux, name string) error {
	raw, err := files.ReadFile(name + ".json")
	if err != nil {
		return err
	}
	var spec map[string]any
	if err = json.Unmarshal(raw, &spec); err != nil {
		return err
	}
	yml, err := yaml.Marshal(spec)
	if err != nil {
		return err
	}
	serve := func(path, contentType string, body []byte) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.Write(body)
		})
	}
	html, _ := files.ReadFile("index.html")
	js, _ := files.ReadFile("reference.js")
	serve("/docs/{$}", "text/html; charset=utf-8", html)
	serve("/docs/js/scalar.js", "text/javascript; charset=utf-8", js)
	serve("/docs/openapi.json", "application/json", raw)
	serve("/docs/openapi.yaml", "application/yaml", yml)
	return nil
}
