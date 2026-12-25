package controllers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
)

// Exercise the entire allowlist at the HTTP boundary. Unimplemented
// documents must fail closed even when their operation names are familiar.
func TestDocumentInventory(t *testing.T) {
	docs, err := LoadQueries("../../../src/authz/graphql-whitelist")
	if err != nil {
		t.Fatal(err)
	}
	coverage, err := os.ReadFile("../../docs/coverage.md")
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{}
	for _, suffix := range regexp.MustCompile(`\b[0-9a-f]{6}\b`).FindAllString(string(coverage), -1) {
		expected[suffix] = true
	}
	h := Server{Queries: docs}.Handler()
	var supported int
	for doc, suffix := range docs {
		body, _ := json.Marshal(map[string]any{"query": doc, "variables": map[string]any{"first": 5, "org": "org", "search": "test"}})
		r := httptest.NewRequest(http.MethodPost, "/gql/api", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if expected[suffix] {
			supported++
			if w.Code != 403 && w.Code != 200 {
				t.Errorf("document %s status %d", suffix, w.Code)
			}
		} else if w.Code != 501 {
			t.Errorf("undocumented document %s status %d", suffix, w.Code)
		}
	}
	t.Logf("%d of %d distinct documents dispatched", supported, len(docs))
}

func TestRESTInventory(t *testing.T) {
	inventory, err := os.ReadFile("../../docs/rest.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`(?m)^\| ([A-Z]+) \| (/[^ ]+) \| (Routed|Unavailable) \|$`).FindAllStringSubmatch(string(inventory), -1)
	if len(rows) != 133 {
		t.Fatalf("unexpected REST inventory length %d", len(rows))
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	mux := Server{}.Handler().(*http.ServeMux)
	for _, row := range rows {
		path := param.ReplaceAllString(row[2], "example")
		r := httptest.NewRequest(row[1], path, nil)
		h, pattern := mux.Handler(r)
		if row[3] == "Routed" {
			if pattern == "/" || pattern == "" {
				t.Errorf("missing route %s %s", row[1], path)
			}
			continue
		}
		if pattern != "/" && pattern != row[1]+" "+path {
			t.Errorf("unexpected route %s %s matched %s", row[1], path, pattern)
			continue
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotImplemented {
			t.Errorf("unavailable route %s returned %d", path, w.Code)
		}
	}
}

func TestInvalidHistoricalQueriesCannotMutate(t *testing.T) {
	docs, err := LoadQueries("../../../src/authz/graphql-whitelist")
	if err != nil {
		t.Fatal(err)
	}
	h := Server{Queries: docs}.Handler()
	checked := 0
	for doc, id := range docs {
		code, invalid := map[string]string{"ea167e": "GRAPHQL_PARSE_FAILED", "eab65c": "GRAPHQL_VALIDATION_FAILED"}[id]
		if !invalid {
			continue
		}
		checked++
		body, _ := json.Marshal(map[string]any{"query": doc, "variables": map[string]any{"prodId": "1", "consumerId": "2"}})
		req := httptest.NewRequest("POST", "/gql/api", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var response struct {
			Data   json.RawMessage
			Errors []struct{ Extensions struct{ Code string } }
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Data) != 0 || len(response.Errors) != 1 || response.Errors[0].Extensions.Code != code {
			t.Errorf("%s returned %d %s", id, w.Code, w.Body.String())
		}
	}
	if checked != 2 {
		t.Fatalf("checked %d invalid documents", checked)
	}
}
