package main

import "github.com/cedar-policy/cedar-go"

// These indexes describe the stored relationships without filtering by the
// caller. Scope permissions use stable IDs, UMA policies use action names.
type scopeKey struct{ resource, scope string }
type subjects struct{ users, clients, groups []cedar.Value }

func (s subjects) record() cedar.Record {
	return cedar.NewRecord(cedar.RecordMap{
		"users": cedar.NewSet(s.users...), "clients": cedar.NewSet(s.clients...),
		"groups": cedar.NewSet(s.groups...),
	})
}

type facts struct {
	principal, client cedar.EntityUID
	entities          cedar.EntityMap
	links             map[scopeKey]cedar.Record
}

var noSubjects = subjects{}.record()

func (f facts) subjects(resource, scope string) cedar.Record {
	if record, ok := f.links[scopeKey{resource, scope}]; ok {
		return record
	}
	return noSubjects
}

func (f facts) request(resource string, sc ref) cedar.Request {
	return cedar.Request{
		Principal: f.principal, Action: uid("Action", sc.Name), Resource: uid("Resource", resource),
		Context: cedar.NewRecord(cedar.RecordMap{
			"client": f.client, "scope": uid("Scope", sc.ID),
			"local": f.subjects(resource, sc.ID), "global": f.subjects("", sc.ID),
		}),
	}
}

func (st *state) facts(who identity, groups []string) facts {
	principal := uid("User", who.Sub)
	var parents []cedar.EntityUID
	for _, group := range groups {
		parents = append(parents, uid("Group", group))
	}
	entities := cedar.EntityMap{principal: {UID: principal, Parents: cedar.NewEntityUIDSet(parents...)}}

	tickets := make(map[string][]cedar.Value)
	for _, g := range st.Grants {
		tickets[g.Resource] = append(tickets[g.Resource], cedar.NewRecord(cedar.RecordMap{
			"requester": uid("User", g.Requester), "scope": uid("Scope", g.Scope),
			"operation": uid("Action", g.ScopeName), "granted": cedar.Boolean(g.Granted),
		}))
	}
	uma := make(map[string][]cedar.Value)
	for _, p := range st.Policies {
		if p.Type != "uma" {
			continue
		}
		for _, action := range p.Scopes {
			add := func(subject cedar.EntityUID) {
				uma[p.Resource] = append(uma[p.Resource], cedar.NewRecord(cedar.RecordMap{
					"subject": subject, "operation": uid("Action", action),
				}))
			}
			for _, user := range p.Users {
				add(uid("User", user))
			}
			for _, client := range p.Clients {
				add(uid("Client", client))
			}
		}
	}
	for _, v := range st.Resources {
		resource := uid("Resource", v.ID)
		var scopes []cedar.Value
		for _, sc := range v.Scopes {
			scopes = append(scopes, cedar.NewRecord(cedar.RecordMap{
				"id": uid("Scope", sc.ID), "operation": uid("Action", sc.Name),
			}))
		}
		entities[resource] = cedar.Entity{UID: resource, Attributes: cedar.NewRecord(cedar.RecordMap{
			"owner": uid("User", v.Owner.ID), "scopes": cedar.NewSet(scopes...),
			"tickets": cedar.NewSet(tickets[v.ID]...), "uma": cedar.NewSet(uma[v.ID]...),
		})}
	}
	return facts{principal: principal, client: uid("Client", who.Client), entities: entities, links: st.scopeLinks()}
}

// Join a scope permission to its single subject policy. Empty resource lists
// occupy a separate bucket, so Cedar can distinguish global from local grants.
func (st *state) scopeLinks() map[scopeKey]cedar.Record {
	byID := make(map[string]policy, len(st.Policies))
	for _, p := range st.Policies {
		byID[p.ID] = p
	}
	links := make(map[scopeKey]subjects)
	for _, p := range st.Policies {
		if p.Type != "scope" || len(p.Policies) != 1 || len(p.Resources) > 1 {
			continue
		}
		target := ""
		if len(p.Resources) == 1 {
			target = p.Resources[0]
			if target == "" { // An invalid explicit target must never become global.
				continue
			}
		}
		linked := byID[p.Policies[0]]
		for _, scope := range p.Scopes {
			key := scopeKey{target, scope}
			s := links[key]
			switch linked.Type {
			case "user":
				for _, user := range linked.Users {
					s.users = append(s.users, uid("User", user))
				}
			case "client":
				for _, client := range linked.Clients {
					s.clients = append(s.clients, uid("Client", client))
				}
			case "group":
				for _, group := range linked.Groups {
					s.groups = append(s.groups, uid("Group", group.ID))
				}
			}
			links[key] = s
		}
	}
	records := make(map[scopeKey]cedar.Record, len(links))
	for k, s := range links {
		records[k] = s.record()
	}
	return records
}
