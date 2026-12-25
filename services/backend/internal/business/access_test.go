package business

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

type collectionStore struct {
	Directory
	flow string
}

func (s collectionStore) Collect(_ context.Context, owner, id string, issue func(data.PendingKey) (data.IssuedKey, error)) error {
	if owner != "owner" || id != "request" {
		return data.ErrRequest
	}
	_, err := issue(data.PendingKey{Flow: s.flow, ClientID: "consumer"})
	if err != nil {
		return err
	}
	return errors.New("database failed")
}

func TestCollectCompensates(t *testing.T) {
	for _, failKey := range []bool{true, false} {
		var deleted bool
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "POST /consumers":
				w.Write([]byte(`{"id":"consumer"}`))
			case "POST /consumers/consumer/key-auth":
				if failKey {
					w.WriteHeader(500)
					return
				}
				w.Write([]byte(`{"id":"key","key":"never-return"}`))
			case "DELETE /consumers/consumer":
				deleted = true
				w.WriteHeader(204)
			default:
				t.Error("unexpected operation")
			}
		}))
		g := Gateways{Store: collectionStore{flow: "kong-api-key-acl"}, KC: data.Keycloak{Kong: upstream.URL}}
		credential, err := g.Collect(context.Background(), data.Identity{UserID: "owner"}, "request")
		upstream.Close()
		if err == nil || credential != "" || !deleted {
			t.Fatal("failed collection did not roll back")
		}
	}
}

func TestAccessRequiresOwnershipAndACL(t *testing.T) {
	g := Gateways{Store: collectionStore{flow: "kong-api-key-only"}}
	u := data.Identity{UserID: "owner"}
	if _, err := g.Submit(context.Background(), u, data.AccessRequest{Requestor: "other"}); !errors.Is(err, Forbidden) {
		t.Fatal(err)
	}
	if _, err := g.Collect(context.Background(), u, "request"); !errors.Is(err, Unsupported) {
		t.Fatal(err)
	}
	if err := g.CanReview(context.Background(), u, ""); !errors.Is(err, Forbidden) {
		t.Fatal(err)
	}
}

func TestReviewPermissionIsScopedToSelectedGateway(t *testing.T) {
	ns := "gateway"
	u := data.Identity{UserID: "user", Namespace: &ns}
	for _, tc := range []struct {
		resource, scope string
		allow           bool
	}{
		{"gateway", "Access.Manage", true},
		{"other", "Access.Manage", false},
		{"gateway", "Namespace.View", false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("permission") != "gateway#Access.Manage" || r.Header.Get("Authorization") != "Bearer subject" {
				t.Error("wrong access check")
			}
			json.NewEncoder(w).Encode([]data.Permission{{Name: tc.resource, Scopes: []string{tc.scope}}})
		}))
		g := Gateways{KC: data.Keycloak{Issuer: server.URL, Client: "portal"}}
		err := g.CanReview(context.Background(), u, "subject")
		server.Close()
		if (err == nil) != tc.allow {
			t.Errorf("%s %s: %v", tc.resource, tc.scope, err)
		}
	}
}
