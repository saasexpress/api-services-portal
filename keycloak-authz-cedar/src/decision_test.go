package main

import (
	"slices"
	"testing"

	"github.com/cedar-policy/cedar-go"
)

func TestIsolation(t *testing.T) {
	a := ref{ID: "a", Name: "view"}
	b := ref{ID: "b", Name: "edit"}
	st := state{
		Resources: []resource{{ID: "first", Scopes: []ref{a, b}}, {ID: "other", Scopes: []ref{a, b}}},
		Grants:    []grant{{Requester: "alice", Resource: "first", Scope: "a", ScopeName: "view", Granted: true}, {Requester: "alice", Resource: "other", Scope: "b", ScopeName: "edit"}},
		Policies:  []policy{{Type: "uma", Resource: "other", Clients: []string{"service"}, Scopes: []string{"edit"}}},
	}
	for _, tc := range []struct{ sub, client, scope, want string }{
		{"alice", "portal", "view", "first"},
		{"bob", "portal", "view", ""},
		{"alice", "portal", "edit", ""},
		{"bob", "service", "edit", "other"},
		{"bob", "service", "view", ""},
	} {
		got := st.evaluate(identity{Sub: tc.sub, Client: tc.client}, nil, []request{{Scopes: []string{tc.scope}}})
		if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || got[0].ID != tc.want) {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}

// Check named reasons as well as the final decision. A deny caused by a
// missing attribute or a broken policy must not pass a negative test.
func checkDecision(t *testing.T, f facts, resourceID string, scope ref, want bool, reasons ...string) {
	t.Helper()
	ok, diag := authorize(f.entities, f.request(resourceID, scope))
	var got []string
	for _, r := range diag.Reasons {
		got = append(got, string(r.PolicyID))
	}
	slices.Sort(got)
	slices.Sort(reasons)
	if len(diag.Errors) > 0 || ok != want || !slices.Equal(got, reasons) {
		t.Fatalf("%s/%s: got %t %v errors %v, want %t %v", resourceID, scope.Name, ok, got, diag.Errors, want, reasons)
	}
}

func TestNamedPoliciesCompose(t *testing.T) {
	view, edit := ref{ID: "v", Name: "view"}, ref{ID: "e", Name: "edit"}
	who := identity{Sub: "alice", Client: "portal"}
	st := state{
		Resources: []resource{
			{ID: "a", Owner: ref{ID: "alice"}, Scopes: []ref{view, edit}},
			{ID: "b", Owner: ref{ID: "bob"}, Scopes: []ref{view, edit}},
		},
		Grants: []grant{{Resource: "a", Requester: "alice", Scope: "v", ScopeName: "view", Granted: true}},
		Policies: []policy{
			{Type: "uma", Resource: "a", Users: []string{"alice"}, Clients: []string{"portal"}, Scopes: []string{"view"}},
			{ID: "members", Type: "group", Groups: []ref{{ID: "team"}}},
			{ID: "people", Type: "user", Users: []string{"alice"}},
			{ID: "apps", Type: "client", Clients: []string{"portal"}},
			{Type: "scope", Resources: []string{"a"}, Scopes: []string{"v"}, Policies: []string{"members"}},
			{Type: "scope", Resources: []string{"a"}, Scopes: []string{"v"}, Policies: []string{"people"}},
			{Type: "scope", Resources: []string{"a"}, Scopes: []string{"v"}, Policies: []string{"apps"}},
		},
	}
	f := st.facts(who, []string{"team"})
	checkDecision(t, f, "a", view, true, "resource-owner", "direct-grant", "uma-user", "uma-client", "scope-group", "scope-user", "scope-client")
	checkDecision(t, f, "a", edit, true, "resource-owner")
	checkDecision(t, f, "b", view, false)
	// Even an owner with a matching UMA grant cannot use a stale scope ID.
	checkDecision(t, f, "a", ref{ID: "stale", Name: "view"}, false, "registered-scope")
	checkDecision(t, f, "a", ref{ID: "v", Name: "edit"}, false, "registered-scope")

	st.Resources[0].Owner.ID = "bob"
	st.Grants[0].Granted = false
	checkDecision(t, st.facts(who, nil), "a", view, true, "uma-user", "uma-client", "scope-user", "scope-client")
	st.Policies = nil
	checkDecision(t, st.facts(who, nil), "a", view, false)
	st.Grants[0].Granted = true
	checkDecision(t, st.facts(who, nil), "a", view, true, "direct-grant")
	st.Grants[0].Scope = "e"
	checkDecision(t, st.facts(who, nil), "a", view, false)
	checkDecision(t, st.facts(who, nil), "a", edit, false)
}

func TestScopedPolicySubjects(t *testing.T) {
	view, edit := ref{ID: "v", Name: "view"}, ref{ID: "e", Name: "edit"}
	for _, kind := range []string{"group", "user", "client"} {
		t.Run(kind, func(t *testing.T) {
			st := state{
				Resources: []resource{{ID: "a", Scopes: []ref{view, edit}}, {ID: "b", Scopes: []ref{view}}, {ID: "c", Scopes: []ref{edit}}},
				Policies: []policy{
					{ID: "role", Type: kind},
					{ID: "perm", Type: "scope", Scopes: []string{"v"}, Policies: []string{"role"}},
				},
			}
			who := identity{Sub: "another", Client: "other"}
			var groups []string
			switch kind {
			case "group":
				st.Policies[0].Groups = []ref{{ID: "subject"}}
				groups = []string{"subject"}
			case "client":
				st.Policies[0].Clients = []string{"subject"}
				who.Client = "subject"
			case "user":
				st.Policies[0].Users = []string{"subject"}
				who.Sub = "subject"
			}
			f := st.facts(who, groups)
			checkDecision(t, f, "a", view, true, "scope-"+kind)
			checkDecision(t, f, "b", view, true, "scope-"+kind)
			checkDecision(t, f, "a", edit, false)
			checkDecision(t, f, "c", view, false, "registered-scope")

			// The same identifier in the wrong entity type must not match.
			wrong := identity{Sub: "subject", Client: "subject"}
			if kind == "user" {
				wrong.Sub = "another"
			}
			if kind == "client" {
				wrong.Client = "another"
			}
			checkDecision(t, st.facts(wrong, nil), "b", view, false)
			st.Policies[1].Resources = []string{"b"}
			checkDecision(t, st.facts(who, groups), "a", view, false)
			checkDecision(t, st.facts(who, groups), "b", view, true, "scope-"+kind)
			st.Policies[1].Resources = []string{""}
			checkDecision(t, st.facts(who, groups), "b", view, false)
			st.Policies[1].Resources = nil
			st.Policies[1].Policies = []string{"missing"}
			checkDecision(t, st.facts(who, groups), "a", view, false)
		})
	}
}

func TestManagementRequiresBothClaims(t *testing.T) {
	s := server{uuid: "server", serviceUser: "service-account", client: "gateway"}
	for _, tc := range []struct {
		sub, client string
		want        bool
	}{
		{"service-account", "gateway", true},
		{"service-account", "other", false},
		{"other", "gateway", false},
		{"gateway", "service-account", false},
	} {
		if s.canManage(identity{Sub: tc.sub, Client: tc.client}) != tc.want {
			t.Errorf("management decision for %+v", tc)
		}
	}
}

func TestEvaluationErrorFailsClosed(t *testing.T) {
	// Ownership matches but the resource lacks the scope registration facts.
	f := (&state{}).facts(identity{Sub: "alice", Client: "portal"}, nil)
	req := f.request("missing", ref{ID: "v", Name: "view"})
	f.entities[req.Resource] = cedar.Entity{UID: req.Resource, Attributes: cedar.NewRecord(cedar.RecordMap{
		"owner": f.principal, "tickets": cedar.NewSet(), "uma": cedar.NewSet(),
	})}
	ok, diag := authorize(f.entities, req)
	if ok || len(diag.Errors) != 1 || diag.Errors[0].PolicyID != "registered-scope" || len(diag.Reasons) != 1 || diag.Reasons[0].PolicyID != "resource-owner" {
		t.Fatalf("expected denial despite owner permit: %+v", diag)
	}
}

func TestUMAPreservesSubjectActionPairs(t *testing.T) {
	view, edit := ref{ID: "v", Name: "view"}, ref{ID: "e", Name: "edit"}
	st := state{
		Resources: []resource{{ID: "a", Scopes: []ref{view, edit}}},
		Policies: []policy{
			{Type: "uma", Resource: "a", Users: []string{"same"}, Scopes: []string{"view"}},
			{Type: "uma", Resource: "a", Clients: []string{"same"}, Scopes: []string{"edit"}},
		},
	}
	user := st.facts(identity{Sub: "same", Client: "other"}, nil)
	client := st.facts(identity{Sub: "other", Client: "same"}, nil)
	checkDecision(t, user, "a", view, true, "uma-user")
	checkDecision(t, user, "a", edit, false)
	checkDecision(t, client, "a", view, false)
	checkDecision(t, client, "a", edit, true, "uma-client")
}

func TestResourceManagementNameDoesNotConferAdministration(t *testing.T) {
	s := server{uuid: "gateway", serviceUser: "service", client: "portal"}
	who := identity{Sub: "alice", Client: "portal"}
	manage := ref{ID: "m", Name: "manage"}
	st := state{Resources: []resource{{ID: s.uuid, Owner: ref{ID: who.Sub}, Scopes: []ref{manage}}}}
	checkDecision(t, st.facts(who, nil), s.uuid, manage, true, "resource-owner")
	if s.canManage(who) {
		t.Fatal("resource owner received management API access")
	}
}
