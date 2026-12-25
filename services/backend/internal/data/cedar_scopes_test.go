package data

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestCedarRenameKeepsScopesAndOwner(t *testing.T) {
	updated := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"_id":"r","name":"gw1","type":"namespace","owner":{"id":"owner"},"resource_scopes":[{"id":"s1","name":"Namespace.View"},{"id":"s2","name":"Namespace.Manage"}]}`))
			return
		}
		var body struct {
			DisplayName string
			Owner       Ref
			Scopes      []string
			ReadScopes  json.RawMessage `json:"resource_scopes"`
		}
		if r.Method != "PUT" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Owner.ID != "owner" || body.DisplayName != "Apple Pie" || !slices.Equal(body.Scopes, []string{"Namespace.View", "Namespace.Manage"}) || body.ReadScopes != nil {
			t.Errorf("unexpected replacement: %+v", body)
		}
		updated = true
		w.WriteHeader(204)
	}))
	defer srv.Close()
	k := Keycloak{AuthzIssuer: srv.URL}
	if err := k.Rename(t.Context(), "token", "r", "gw1", "Apple Pie"); err != nil || !updated {
		t.Fatalf("rename: %v, updated: %v", err, updated)
	}
}

func TestCedarProvisionResolvesResourceScopeIDs(t *testing.T) {
	var scopes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/resource_set/r"):
			w.Write([]byte(`{"_id":"r","name":"org/unit","resource_scopes":[{"id":"id2","name":"Dataset.Manage"},{"id":"id1","name":"Namespace.Assign"}]}`))
		case strings.Contains(r.URL.Path, "/group-by-path/"):
			json.NewEncoder(w).Encode(Group{ID: "g", Name: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]})
		case strings.HasSuffix(r.URL.Path, "/policy/search"):
			json.NewEncoder(w).Encode(map[string]string{"id": "p", "type": "group", "name": r.URL.Query().Get("name")})
		case strings.HasSuffix(r.URL.Path, "/permission"):
			w.Write([]byte("[]"))
		case strings.HasSuffix(r.URL.Path, "/permission/scope") && r.Method == "POST":
			var body struct{ Scopes []string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			scopes = body.Scopes
			w.WriteHeader(201)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	k := Keycloak{Issuer: srv.URL + "/realms/master", AuthzIssuer: srv.URL}
	provision := func(names ...string) error {
		return k.provisionRoles(t.Context(), "token", srv.URL, "org/unit", "r", "/ca.bc.gov", "unit", map[string][]string{"organization-admin": names}, "")
	}
	if err := provision("Namespace.Assign", "Dataset.Manage"); err != nil || !slices.Equal(scopes, []string{"id1", "id2"}) {
		t.Fatalf("provision: %v, scopes: %v", err, scopes)
	}
	scopes = nil
	if err := provision("Unknown"); err != ErrRequest || scopes != nil {
		t.Fatalf("unexpected missing-scope result: %v, scopes: %v", err, scopes)
	}
}
