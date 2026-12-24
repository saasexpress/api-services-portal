package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func fixture(t *testing.T) archive {
	t.Helper()
	sc := ref{ID: "scope", Name: "Namespace.View"}
	granted := true
	s := state{
		Scopes:    []ref{sc},
		Resources: []resource{{ID: "rid", Name: "platform", Type: "namespace", Owner: ref{ID: "uuid"}, Scopes: []ref{sc}}},
		Grants:    []grant{{ID: "gid", Resource: "rid", ResourceName: "platform", Scope: "scope", ScopeName: sc.Name, Owner: "uuid", Requester: "subject", RequesterName: "user", Granted: &granted}},
		Policies: []policy{
			{ID: "group", Type: "group", Name: "group", Logic: "POSITIVE", Strategy: "UNANIMOUS", Groups: []ref{{ID: "group-id"}}},
			{ID: "perm", Type: "scope", Name: "permission", Logic: "POSITIVE", Strategy: "UNANIMOUS", Resources: []string{"rid"}, Scopes: []string{"scope"}, Policies: []string{"group"}},
			{ID: "uma", Type: "uma", Name: "machine", Logic: "POSITIVE", Strategy: "UNANIMOUS", Resource: "rid", Clients: []string{"service"}, Scopes: []string{sc.Name}},
		},
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return archive{Format: version, Issuer: "https://identity.test/realms/demo", Client: "uuid", Created: time.Now().UTC(), State: raw}
}

func TestArchive(t *testing.T) {
	a := fixture(t)
	path := filepath.Join(t.TempDir(), "archive.json")
	if err := a.save(path); err != nil {
		t.Fatal(err)
	}
	if err := a.save(path); err == nil {
		t.Fatal("existing archive overwritten")
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm()&0077 != 0 {
		t.Fatal("archive must be private")
	}
	if _, err = load(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OIDC_ISSUER", "https://wrong.test/realms/demo")
	t.Setenv("CLIENT_UUID", a.Client)
	if err = run(t.Context(), []string{"import", "-in", path, "-apply"}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("issuer guard failed: %v", err)
	}
	if err = run(t.Context(), []string{"import", "-in", path, "-replace"}); err == nil {
		t.Fatal("replace without apply or backup was accepted")
	}
	for _, raw := range []string{"null", "{} {}", "{\"unknown\":true}"} {
		a.State = json.RawMessage(raw)
		if _, err := a.validate(); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestRejectUnsafeState(t *testing.T) {
	for name, change := range map[string]func(*state){
		"missing group":           func(s *state) { s.Policies[1].Policies = []string{"missing"} },
		"negative rule":           func(s *state) { s.Policies[0].Logic = "NEGATIVE" },
		"children":                func(s *state) { s.Policies[0].Groups[0].Extend = true },
		"multiple dependencies":   func(s *state) { s.Policies[1].Policies = []string{"group", "group"} },
		"unknown scope":           func(s *state) { s.Policies[2].Scopes = []string{"missing"} },
		"unknown action":          func(s *state) { s.Grants[0].Scope = "missing" },
		"missing approval status": func(s *state) { s.Grants[0].Granted = nil },
		"duplicate grant":         func(s *state) { s.Grants = append(s.Grants, s.Grants[0]) },
		"unsupported kind":        func(s *state) { s.Policies[0].Type = "time" },
	} {
		t.Run(name, func(t *testing.T) {
			s, err := fixture(t).validate()
			if err != nil {
				t.Fatal(err)
			}
			change(&s)
			if err = s.validate(); err == nil {
				t.Fatal("unsafe state accepted")
			}
		})
	}
}

func TestTicketPolicy(t *testing.T) {
	s, err := fixture(t).validate()
	if err != nil {
		t.Fatal(err)
	}
	p := policy{Name: "2606697c-1cc3-4713-8900-b8fff5b203dd", Owner: "uuid", Resource: "rid", Scopes: []string{"Namespace.View"}, Users: []string{"user"}}
	if !ticketPolicy(p, s.Grants) {
		t.Fatal("grant companion was not identified")
	}
	p.Scopes = append(p.Scopes, "Namespace.Manage")
	if ticketPolicy(p, s.Grants) {
		t.Fatal("unmatched scope was lost")
	}
	p.Scopes = p.Scopes[:1]
	*s.Grants[0].Granted = false
	if ticketPolicy(p, s.Grants) {
		t.Fatal("pending grant cannot represent an active policy")
	}
}

func TestLiveExportContract(t *testing.T) {
	const prefix = "/admin/realms/demo/clients/uuid/authz/resource-server"
	const realm = "/realms/demo"
	// Cap the scope page at one row to exercise pagination on a short page.
	rows := map[string]string{
		prefix + "/scope":                             `[{"id":"s","name":"View"}]`,
		prefix + "/resource":                          `[{"_id":"r","type":"namespace","name":"gateway","owner":{"id":"uuid"},"scopes":[{"id":"s","name":"View"}]}]`,
		prefix + "/policy":                            `[{"id":"p","name":"client","logic":"POSITIVE","decisionStrategy":"UNANIMOUS","type":"client","config":{"clients":"[\"machine-id\"]"}},{"id":"permission","name":"grant","logic":"POSITIVE","decisionStrategy":"UNANIMOUS","type":"scope","config":{}}]`,
		realm + "/authz/protection/uma-policy":        `[{"id":"uma","name":"uma","owner":"uuid","type":"uma","scopes":["View"],"logic":"POSITIVE","decisionStrategy":"UNANIMOUS","clients":["machine"]}]`,
		realm + "/authz/protection/permission/ticket": `[]`,
	}
	details := map[string]string{
		prefix:                                           `{"id":"uuid","name":"portal","policyEnforcementMode":"ENFORCING","decisionStrategy":"AFFIRMATIVE"}`,
		"/admin/realms/demo/clients/machine-id":          `{"clientId":"machine"}`,
		prefix + "/policy/permission/resources":          `[{"_id":"r"}]`,
		prefix + "/policy/permission/scopes":             `[{"id":"s"}]`,
		prefix + "/policy/permission/associatedPolicies": `[{"id":"p"}]`,
		prefix + "/policy/uma/resources":                 `[{"_id":"r"}]`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == realm+"/protocol/openid-connect/token" {
			id, secret, _ := r.BasicAuth()
			if id != "portal" || secret != "secret" || r.FormValue("grant_type") != "client_credentials" {
				t.Error("unexpected credentials")
			}
			fmt.Fprint(w, `{"access_token":"pat"}`)
			return
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer pat" {
			t.Error("invalid Keycloak read")
		}
		if page, ok := rows[r.URL.Path]; ok {
			first := r.URL.Query().Get("first")
			switch {
			case first == "0":
				fmt.Fprint(w, page)
			case first == "1" && r.URL.Path == prefix+"/scope":
				fmt.Fprint(w, `[{"id":"s2","name":"Edit"}]`)
			default:
				fmt.Fprint(w, "[]")
			}
			return
		}
		if data, ok := details[r.URL.Path]; ok {
			fmt.Fprint(w, data)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	a := fixture(t)
	a.Issuer = server.URL + realm
	s, _, err := exportKeycloak(t.Context(), a, "portal", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.validate(); err != nil {
		t.Fatal(err)
	}
	if len(s.Scopes) != 2 || len(s.Policies) != 3 || s.Policies[0].Clients[0] != "machine" || s.Policies[2].Resource != "r" {
		t.Fatalf("incomplete export: %+v", s)
	}
}

func TestPostgres(t *testing.T) {
	dsn := os.Getenv("MIGRATE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MIGRATE_TEST_DATABASE_URL to a disposable PostgreSQL URI")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" {
		t.Fatal("expected a PostgreSQL URI")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	schema := fmt.Sprintf("migration_test_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	if _, err = conn.Exec(ctx, "SET search_path TO "+schema+`; CREATE TABLE authz_state(tenant text PRIMARY KEY, data jsonb NOT NULL); CREATE TABLE uma_ticket(tenant text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	a := fixture(t)
	if _, err = conn.Exec(ctx, "INSERT INTO authz_state VALUES($1,'{}'),('other','{}')", a.tenant()); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "INSERT INTO uma_ticket VALUES($1),('other')", a.tenant()); err != nil {
		t.Fatal(err)
	}
	check := func(empty bool, count int) {
		t.Helper()
		var unchanged bool
		var tickets int
		if err := conn.QueryRow(ctx, `SELECT data='{}'::jsonb,(SELECT count(*) FROM uma_ticket) FROM authz_state WHERE tenant=$1`, a.tenant()).Scan(&unchanged, &tickets); err != nil || unchanged != empty || tickets != count {
			t.Fatalf("unchanged=%t tickets=%d err=%v", unchanged, tickets, err)
		}
	}
	apply := func(a archive, write, replace bool, backup string) error {
		return applyImport(ctx, a, u.String(), write, replace, backup)
	}
	if err = apply(a, false, false, ""); err != nil {
		t.Fatal(err)
	}
	check(true, 2)
	if err = apply(a, true, false, ""); err != nil {
		t.Fatal(err)
	}
	check(false, 1)
	if err = apply(a, true, false, ""); err != nil {
		t.Fatal(err)
	}
	empty := a
	empty.State = json.RawMessage("{}")
	if err = apply(empty, true, false, ""); err == nil {
		t.Fatal("unguarded overwrite")
	}
	check(false, 1)
	backup := filepath.Join(t.TempDir(), "backup.json")
	if err = apply(empty, true, true, backup); err != nil {
		t.Fatal(err)
	}
	check(true, 1)
	restored, err := load(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err = apply(restored, true, false, ""); err != nil {
		t.Fatal(err)
	}
	if err = apply(empty, true, true, backup); err == nil {
		t.Fatal("reused existing backup file")
	}
	check(false, 1)
}
