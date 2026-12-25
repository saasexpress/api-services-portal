package business

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func TestIdentifiers(t *testing.T) {
	for kind, pattern := range map[string]string{"environment": "^[A-F0-9]{8}$", "product": "^[A-F0-9]{12}$", "application": "^[A-F0-9]{11}$", "gateway": "^gw-[a-f0-9]{5}$"} {
		id, ok := Identifier("v3", kind)
		if !ok || !regexp.MustCompile(pattern).MatchString(id) {
			t.Fatal(kind, id)
		}
	}
	if _, ok := Identifier("v2", "gateway"); ok {
		t.Fatal("gateway is v3 only")
	}
}

func TestScopeMapping(t *testing.T) {
	if !slices.Equal(rolesFor("idir", []string{"Namespace.View", "Access.Manage"}), []string{"provider-user", "access-manager", "portal-user", "idir-user"}) {
		t.Fatal("view roles")
	}
	if slices.Contains(rolesFor("idir", nil), "api-owner") {
		t.Fatal("role retained after clear")
	}
}

func TestPersistedVariables(t *testing.T) {
	for _, v := range []string{"null", "{}", "42"} {
		if _, ok := Resolve("baaf73", "ListOrganizationUnits", map[string]json.RawMessage{"org": []byte(v)}); ok {
			t.Fatal(v)
		}
	}
	q, ok := Resolve("baaf73", "ListOrganizationUnits", map[string]json.RawMessage{"org": []byte(`"dept"`)})
	if !ok || q.Value != "dept" || q.Allowed(Session{Anonymous: true}) {
		t.Fatal(q)
	}
	if _, ok := Resolve("baaf73", "Other", nil); ok {
		t.Fatal("wrong operation")
	}
}

func TestAvailability(t *testing.T) {
	r := Availability("reports", "abc", map[string]bool{"reports-dev": true, "abc-reports.test.api.gov.bc.ca": true})
	if r.Available || r.Suggestion.ServiceName != "abc-3-reports" {
		t.Fatal(r)
	}
}

func TestCatalog(t *testing.T) {
	entries := []data.Entry{}
	for _, name := range []string{"one", "two"} {
		entries = append(entries, data.Entry{Dataset: map[string]any{"name": "catalog", "tags": `["a"]`, "notes": nil, "id": "1"}, Product: map[string]any{"name": name, "environments": []any{map[string]any{"name": "dev", "active": false, "anonymous": false}}}})
	}
	result, err := Catalog(entries, false, true)
	if err != nil || len(result) != 1 || len(result[0]["products"].([]map[string]any)) != 2 {
		t.Fatal(err, result)
	}
	if _, ok := result[0]["id"]; ok {
		t.Fatal("detail leaked internal ID")
	}
	if _, ok := result[0]["notes"]; ok {
		t.Fatal("null field")
	}
}
