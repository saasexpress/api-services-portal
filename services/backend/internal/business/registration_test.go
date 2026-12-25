package business

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func TestClientApprovalAndRollback(t *testing.T) {
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realms/demo/protocol/openid-connect/token" {
			if r.FormValue("client_id") != "issuer" || r.FormValue("grant_type") != "client_credentials" {
				t.Error("unexpected registration credentials")
			}
			w.Write([]byte(`{"access_token":"token"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("missing admin authorization")
		}
		path := strings.TrimPrefix(r.URL.Path, "/admin/realms/demo")
		if r.Method != "GET" {
			writes = append(writes, r.Method+" "+path)
			if strings.Contains(path, "mappings") {
				var roles []struct{ ID string }
				if json.NewDecoder(r.Body).Decode(&roles) != nil || len(roles) != 1 || roles[0].ID != "read-id" {
					t.Error("wrong role mapping")
				}
			}
			w.WriteHeader(204)
			return
		}
		bodies := map[string]string{
			"/clients/consumer":                                 `{"clientId":"app","enabled":false,"publicClient":false,"defaultClientScopes":["profile"]}`,
			"/clients":                                          `[{"id":"resource","clientId":"audience"}]`,
			"/client-scopes":                                    `[{"id":"scope","name":"roles"}]`,
			"/clients/consumer/service-account-user":            `{"id":"principal"}`,
			"/clients/resource/roles":                           `[{"id":"read-id","name":"read"},{"id":"unmanaged","name":"owner"}]`,
			"/users/principal/role-mappings/clients/resource":   `[{"id":"unmanaged","name":"owner"}]`,
			"/clients/consumer/scope-mappings/clients/resource": `[]`,
		}
		if path == "/clients" && r.URL.Query().Get("clientId") != "audience" {
			t.Error("wrong audience")
		}
		if bodies[path] == "" {
			t.Errorf("unexpected read %q", path)
		}
		w.Write([]byte(bodies[path]))
	}))
	defer server.Close()
	g := Gateways{KC: data.Keycloak{Issuer: server.URL + "/realms/demo"}}
	c := data.ManagedClient{ID: "consumer", ClientID: "app", Registration: data.Registration{IssuerURL: g.KC.Issuer, ClientID: "issuer", ClientSecret: "test", ClientRegistration: "managed", Audience: "audience", AvailableScopes: "[]", AvailableRoles: `["read"]`}}
	for _, raw := range []string{`{"roles":["owner"]}`, `{"defaultClientScopes":["unlisted"]}`, `{"roles":["read","read"]}`} {
		if _, err := g.setScopes(context.Background(), c, raw); !errors.Is(err, Forbidden) {
			t.Fatal(raw, err)
		}
	}
	undo, err := g.setScopes(context.Background(), c, `{"roles":["read"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if err = undo(); err != nil {
		t.Fatal(err)
	}
	want := []string{"PUT /clients/consumer/default-client-scopes/scope", "POST /users/principal/role-mappings/clients/resource", "POST /clients/consumer/scope-mappings/clients/resource", "PUT /clients/consumer", "PUT /clients/consumer", "DELETE /clients/consumer/scope-mappings/clients/resource", "DELETE /users/principal/role-mappings/clients/resource", "DELETE /clients/consumer/default-client-scopes/scope"}
	if !slices.Equal(writes, want) {
		t.Fatal(writes)
	}
}

func TestCatalogUsesGatewayFlagsWithoutExposingConfiguration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/services/service-id/plugins" {
			t.Error(r.URL.Path)
		}
		w.Write([]byte(`{"data":[{"name":"key-auth","enabled":true,"config":{"anonymous":"private-id"},"tags":["aps.two-tiered-hidden"]}]}`))
	}))
	defer server.Close()
	g := Gateways{KC: data.Keycloak{Kong: server.URL}}
	e := map[string]any{"serviceKeys": []any{"service-id"}}
	items, err := g.Catalog(context.Background(), []data.Entry{{Dataset: map[string]any{"name": "dataset"}, Product: map[string]any{"environments": []any{e}}}}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(items)
	if e["anonymous"] != true || e["twoTieredHidden"] != true || strings.Contains(string(raw), "private-id") || strings.Contains(string(raw), "service-id") {
		t.Fatal(string(raw))
	}
}
