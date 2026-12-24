package main

import "testing"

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
