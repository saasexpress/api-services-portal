package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

type directory struct{ business.Directory }

func (directory) Ping(context.Context) error { return nil }
func (directory) Units(_ context.Context, name string) ([]data.Unit, error) {
	if name == "missing" {
		return nil, pgx.ErrNoRows
	}
	return []data.Unit{{Name: "unit", Title: "Health"}}, nil
}

func TestNoBackendFallback(t *testing.T) {
	ui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer ui.Close()
	target, _ := url.Parse(ui.URL)
	h := Server{UI: target, Directory: directory{}}.Handler()
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/", 202}, {"/manager/gateways", 202}, {"/health", 200}, {"/admin/session", 200}, {"/ds/api", 204}, {"/ds/api/v3/organizations/missing", 422}, {"/ds/api/v2/organizations/test", 200}, {"/ds/api/v3/roles", 200}, {"/ds/api/v3/identifiers/gateway", 200}, {"/ds/api/v3/gateways/x/products", 401}, {"/feed/User", 501}, {"/admin/api", 501}, {"/gql/api", 501},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestAllowlist(t *testing.T) {
	docs, err := LoadQueries("../../../authz/graphql-whitelist")
	if err != nil {
		t.Fatal(err)
	}
	h := Server{Queries: docs}.Handler()
	check := func(q string, status int) {
		body, _ := json.Marshal(map[string]string{"query": q})
		r := httptest.NewRequest("POST", "/gql/api", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Errorf("document %q status %d", q, w.Code)
		}
	}
	check("query { unauthorised }", 403)
	found := false
	for doc, id := range docs {
		if id == "b2df18" {
			check(doc, 403)
			check(doc+" ", 403)
			found = true
		}
		if id == "339568" {
			check(doc, 200)
		}
	}
	if !found {
		t.Fatal("missing GetNamespaces document")
	}
}

func TestGatewayForwarding(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/v2/namespaces/team/gateway?dryRun=true" || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected gateway request")
		}
		w.WriteHeader(204)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	r := httptest.NewRequest("PUT", "/gw/api/v3/gateways/team/gateway?dryRun=true", nil)
	r.Header.Set("X-Forwarded-Access-Token", "test")
	r.Header.Set("Cookie", "keystone.sid=private")
	w := httptest.NewRecorder()
	Server{Gateway: u}.Handler().ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestSessionNeedsProxyToken(t *testing.T) {
	h := Server{}.Handler()
	r := httptest.NewRequest("GET", "/admin/session", nil)
	r.AddCookie(&http.Cookie{Name: "keystone.sid", Value: "expired"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal(w.Code, w.Body)
	}
}

type sessionDirectory struct{ directory }

func (sessionDirectory) Session(_ context.Context, key, sub string) (data.Identity, error) {
	if key != digest("current") || sub != "new" {
		return data.Identity{}, pgx.ErrNoRows
	}
	return data.Identity{Sub: "new", Username: "developer"}, nil
}

func TestLoginWithStaleAndCurrentCookies(t *testing.T) {
	r := httptest.NewRequest("GET", "/admin/session", nil)
	r.Header.Set("Cookie", "keystone.sid=stale; keystone.sid=current")
	s := Server{Directory: sessionDirectory{}}
	for _, tc := range []struct{ sub, name, key string }{
		{"new", "developer", digest("current")}, {"other", "developer", ""}, {"new", "other", ""},
	} {
		_, key := s.matchSession(r, data.Identity{Sub: tc.sub, Username: tc.name}, sessionKeys(r))
		if key != tc.key {
			t.Errorf("session binding failed for %q %q", tc.sub, tc.name)
		}
	}
}

func TestGraphQLRejectsMismatchedOperation(t *testing.T) {
	query := "query GetCurrentNamespace { currentNamespace { id } }"
	body, _ := json.Marshal(map[string]string{"query": query, "operationName": "Other"})
	h := Server{Queries: map[string]string{query: "339568"}}.Handler()
	r := httptest.NewRequest("POST", "/gql/api", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Errorf("status %d", w.Code)
	}
}

func TestDeleteGatewayInUse(t *testing.T) {
	w := httptest.NewRecorder()
	gatewayError(w, business.GatewayInUse)
	var body struct {
		Message string
		Fields  map[string]struct{ Message string }
	}
	if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Message != "Unable to delete gateway" || body.Fields["d0"].Message == "" {
		t.Fatal(w.Code, w.Body.String())
	}
}
