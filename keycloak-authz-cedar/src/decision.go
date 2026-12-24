package main

import (
	_ "embed"
	"slices"

	"github.com/cedar-policy/cedar-go"
)

//go:embed decision.cedar
var source []byte
var rules = func() *cedar.PolicySet {
	var p cedar.Policy
	if err := p.UnmarshalCedar(source); err != nil {
		panic(err)
	}
	set := cedar.NewPolicySet()
	set.Add("portal", &p)
	return set
}()

func entities(kind cedar.EntityType, ids []string) cedar.Set {
	values := make([]cedar.Value, 0, len(ids))
	for _, id := range ids {
		values = append(values, cedar.NewEntityUID(kind, cedar.String(id)))
	}
	return cedar.NewSet(values...)
}

func groupIDs(groups []ref) []string {
	var ids []string
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return ids
}

type permission struct {
	ID     string   `json:"rsid"`
	Name   string   `json:"rsname"`
	Scopes []string `json:"scopes"`
}

func (st *state) evaluate(who identity, groups []string, requests []request) []permission {
	principal := cedar.NewEntityUID("User", cedar.String(who.Sub))
	client := cedar.NewEntityUID("Client", cedar.String(who.Client))
	memberships := entities("Group", groups)
	var results []permission
	for _, v := range st.Resources {
		resource := cedar.NewEntityUID("Resource", cedar.String(v.ID))
		allowed := permission{ID: v.ID, Name: v.Name}
		for _, sc := range v.Scopes {
			if !slices.ContainsFunc(requests, func(q request) bool {
				return (q.ID == "" || q.ID == v.ID) && (len(q.Scopes) == 0 || slices.Contains(q.Scopes, sc.Name))
			}) {
				continue
			}
			check := func(targets []string, granted bool, actions, users, clients, groups []string) bool {
				ctx := cedar.NewRecord(cedar.RecordMap{
					"granted": cedar.Boolean(granted), "resources": entities("Resource", targets), "actions": entities("Action", actions),
					"users": entities("User", users), "clients": entities("Client", clients), "groups": entities("Group", groups),
					"client": client, "memberships": memberships,
				})
				decision, _ := cedar.Authorize(rules, nil, cedar.Request{Principal: principal, Resource: resource, Action: cedar.NewEntityUID("Action", cedar.String(sc.Name)), Context: ctx})
				return decision == cedar.Allow
			}
			permit := v.Owner.ID == who.Sub && check([]string{v.ID}, true, []string{sc.Name}, []string{v.Owner.ID}, nil, nil)
			for _, g := range st.Grants {
				if g.Resource == v.ID && g.Scope == sc.ID && check([]string{g.Resource}, g.Granted, []string{g.ScopeName}, []string{g.Requester}, nil, nil) {
					permit = true
					break
				}
			}
			for _, p := range st.Policies {
				if permit {
					break
				}
				switch p.Type {
				case "uma":
					if p.Resource == v.ID {
						permit = check([]string{p.Resource}, true, p.Scopes, p.Users, p.Clients, nil)
					}
				case "scope":
					if len(p.Resources) > 0 && !slices.Contains(p.Resources, v.ID) || !slices.Contains(p.Scopes, sc.ID) {
						continue
					}
					for _, pid := range p.Policies {
						if linked := st.policy(pid); linked != nil && check(p.Resources, true, []string{sc.Name}, linked.Users, linked.Clients, groupIDs(linked.Groups)) {
							permit = true
							break
						}
					}
				}
			}
			if permit {
				allowed.Scopes = append(allowed.Scopes, sc.Name)
			}
		}
		if len(allowed.Scopes) > 0 {
			results = append(results, allowed)
		}
	}
	return results
}
