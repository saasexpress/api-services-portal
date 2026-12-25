package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestProvisionCompensatesOnDatabaseFailure(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == "POST" {
			w.Write([]byte(`{"id":"created"}`))
		}
	}))
	defer srv.Close()
	k := Keycloak{Issuer: srv.URL, Kong: srv.URL}
	failure := errors.New("transaction failed")
	err := k.Provision(context.Background(), "pat", Account{ClientID: "test-client", ResourceID: "ns"}, func(string, string) error { return failure })
	want := []string{"POST /clients-registrations/default", "POST /consumers", "POST /authz/protection/uma-policy/ns", "DELETE /authz/protection/uma-policy/created", "DELETE /consumers/created", "DELETE /clients-registrations/default/test-client"}
	if !errors.Is(err, failure) || !slices.Equal(calls, want) {
		t.Fatal(err, calls)
	}
}

func TestPermissionRecipient(t *testing.T) {
	const email = "team+portal@example.org"
	user := KeycloakUser{ID: "idir", Email: email, Enabled: true, Attributes: map[string][]string{"identity_provider": {"idir"}}}
	legacy := user
	legacy.Username = "person@idir"
	legacy.Attributes = map[string][]string{"identity_provider": {"idir"}, "provider_user_guid": {"AB12"}}
	renamed := user
	renamed.ID = "new-subject"
	renamed.Username = "ab12@person"
	renamed.Attributes = map[string][]string{"identity_provider": {"idir"}, "provider_user_guid": {"AB12"}, "provider_username": {"person"}}
	unrelated := renamed
	unrelated.Attributes = map[string][]string{"identity_provider": {"idir"}, "provider_user_guid": {"OTHER"}, "provider_username": {"person"}}
	disabled := user
	disabled.Enabled = false
	other := user
	other.ID = "other"
	other.Attributes = map[string][]string{"identity_provider": {"github"}}
	for _, tc := range []struct {
		name  string
		users []KeycloakUser
		match bool
	}{
		{"matching provider", []KeycloakUser{other, user}, true},
		{"different provider", []KeycloakUser{other}, false},
		{"disabled", []KeycloakUser{disabled}, false},
		{"ambiguous", []KeycloakUser{user, user}, false},
		{"unknown", nil, false},
		{"legacy and new subject", []KeycloakUser{renamed, legacy}, true},
		{"reversed migration pair", []KeycloakUser{legacy, renamed}, true},
		{"different provider GUID", []KeycloakUser{legacy, unrelated}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/admin/realms/test/users" || r.URL.Query().Get("exact") != "true" || r.URL.Query().Get("email") != email {
					t.Error("expected an exact email lookup")
				}
				json.NewEncoder(w).Encode(tc.users)
			}))
			defer server.Close()
			k := Keycloak{Issuer: server.URL + "/realms/test"}
			id, err := k.FindIDIR(context.Background(), "pat", email)
			if (err == nil) != tc.match || tc.match && id != "idir" {
				t.Fatal("wrong IDIR selection")
			}
		})
	}
}

func TestTicketsAreResourceBound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"resource":"another-gateway"}]`))
	}))
	defer server.Close()
	k := Keycloak{Issuer: server.URL}
	if _, err := k.Tickets(context.Background(), "pat", "selected-gateway"); err == nil {
		t.Fatal("unrelated tickets returned")
	}
}

func TestCedarAuthorizationKeepsKeycloakIdentity(t *testing.T) {
	ctx := context.Background()
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/realms/demo/protocol/openid-connect/token" || r.FormValue("grant_type") != "client_credentials" {
			t.Errorf("unexpected identity request %s", r.URL.Path)
		}
		w.Write([]byte(`{"access_token":"pat"}`))
	}))
	defer identity.Close()
	cedar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/realms/demo/authz/protection/permission":
			if r.Header.Get("Authorization") != "Bearer pat" {
				t.Error("missing protection token")
			}
			w.Write([]byte(`{"ticket":"ticket"}`))
		case "/realms/demo/protocol/openid-connect/token":
			if r.FormValue("ticket") == "ticket" {
				if r.Header.Get("Authorization") != "Bearer subject" {
					t.Error("missing subject")
				}
			} else {
				id, secret, ok := r.BasicAuth()
				if !ok || id != "gateway" || secret != "test-secret" || r.FormValue("subject_token") != "subject" || r.FormValue("permission") != "demo#read" {
					t.Error("incorrect direct permission exchange")
				}
			}
			w.Write([]byte(`[{"rsname":"demo","scopes":["read"]}]`))
		default:
			t.Errorf("unexpected authorization request %s", r.URL.Path)
		}
	}))
	defer cedar.Close()
	k := Keycloak{Issuer: identity.URL + "/auth/realms/demo", AuthzIssuer: cedar.URL + "/realms/demo", Client: "gateway", Secret: "test-secret"}
	if k.admin() != identity.URL+"/auth/admin/realms/demo" || k.authorizationAdmin() != cedar.URL+"/admin/realms/demo" {
		t.Fatal("incorrect admin routing")
	}
	pat, err := k.Login(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := k.Permissions(ctx, pat, "subject", []string{"read"}); err != nil || len(p) != 1 || p[0].Name != "demo" {
		t.Fatal(p, err)
	}
	if p, err := k.Access(ctx, "subject", "demo#read"); err != nil || len(p) != 1 || p[0].Name != "demo" {
		t.Fatal(p, err)
	}
}
