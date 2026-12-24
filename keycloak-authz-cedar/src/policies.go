package main

import (
	"net/http"
	"slices"
	"strings"
)

func hasID(refs []ref, id string) bool {
	return slices.ContainsFunc(refs, func(v ref) bool { return v.ID == id })
}

func (st *state) policy(id string) *policy {
	for i := range st.Policies {
		if st.Policies[i].ID == id {
			return &st.Policies[i]
		}
	}
	return nil
}

func (st *state) save(p policy, key string) result {
	for _, old := range st.Policies {
		if old.Name == p.Name && old.ID != key && old.Resource == p.Resource {
			return conflict
		}
		if old.ID == key && old.Type != p.Type {
			return invalid
		}
	}
	if key == "" {
		p.ID = id()
		st.Policies = append(st.Policies, p)
		return created(p)
	}
	old := st.policy(key)
	if old == nil {
		return missing
	}
	p.ID = key
	*old = p
	return done
}

func (st *state) remove(key, kind string) result {
	p := st.policy(key)
	if p == nil || p.Type != kind {
		return missing
	}
	st.Policies = slices.DeleteFunc(st.Policies, func(p policy) bool { return p.ID == key })
	return done
}

func (st *state) uma(r *http.Request, key, owner string) result {
	q := r.URL.Query()
	switch r.Method {
	case "GET":
		var rows []policy
		for _, p := range st.Policies {
			if p.Type == "uma" && match(q, "resource", p.Resource) && contains(q, p.Name) && (q.Get("scope") == "" || slices.Contains(p.Scopes, q.Get("scope"))) {
				rows = append(rows, p)
			}
		}
		return page(q, rows)
	case "DELETE":
		return st.remove(key, "uma")
	case "PUT", "POST":
		var p policy
		if !decode(r, &p) || p.Name == "" || len(p.Clients)+len(p.Users) == 0 || len(p.Groups) > 0 || (p.Logic != "" && p.Logic != "POSITIVE") {
			return invalid
		}
		rid := key
		if r.Method == "PUT" {
			old := st.policy(key)
			if old == nil || old.Type != "uma" {
				return missing
			}
			rid = old.Resource
		} else {
			key = ""
		}
		v := st.find(rid)
		if v == nil {
			return missing
		}
		for _, n := range p.Scopes {
			if scope(v.Scopes, n).ID == "" {
				return invalid
			}
		}
		p.Resource = rid
		p.Resources = nil
		p.Policies = nil
		p.Owner = owner
		p.Type = "uma"
		p.Logic = "POSITIVE"
		p.Strategy = "AFFIRMATIVE"
		return st.save(p, key)
	}
	return missing
}

func (st *state) admin(r *http.Request, kind, key, owner string) result {
	q := r.URL.Query()
	if r.Method == "GET" {
		if kind == "resource" && key == "" {
			return st.resources(r, key, owner, true)
		}
		if kind == "scope" && key == "" {
			return page(q, st.Scopes)
		}
		if kind != "policy" && kind != "permission" {
			return missing
		}
		if key == "search" {
			for _, p := range st.Policies {
				if p.Name == q.Get("name") && p.Type != "uma" {
					return ok(p)
				}
			}
			return done
		}
		if key != "" {
			a, b, _ := strings.Cut(key, "/")
			if p := st.policy(b); p != nil && p.Type == a {
				return ok(p)
			}
			p := st.policy(a)
			if p == nil {
				return missing
			}
			switch b {
			case "associatedPolicies":
				rows := []policy{}
				for _, id := range p.Policies {
					if v := st.policy(id); v != nil {
						rows = append(rows, *v)
					}
				}
				return ok(rows)
			case "resources":
				rows := []resource{}
				for _, id := range p.Resources {
					if v := st.find(id); v != nil {
						rows = append(rows, *v)
					}
				}
				return ok(rows)
			case "scopes":
				rows := []ref{}
				for _, v := range st.Scopes {
					if slices.Contains(p.Scopes, v.ID) {
						rows = append(rows, v)
					}
				}
				// Portal organization roles expose associated scopes in name order.
				slices.SortFunc(rows, func(a, b ref) int { return strings.Compare(a.Name, b.Name) })
				return ok(rows)
			}
			return missing
		}
		var rows []policy
		for _, p := range st.Policies {
			if p.Type == "uma" || kind == "permission" && p.Type != "scope" || !contains(q, p.Name) || !match(q, "type", p.Type) {
				continue
			}
			if rid := q.Get("resource"); rid != "" && !slices.Contains(p.Resources, rid) {
				continue
			}
			rows = append(rows, p)
		}
		return page(q, rows)
	}
	typ, pid, _ := strings.Cut(key, "/")
	if r.Method == "DELETE" && kind == "policy" && typ == "group" {
		for _, p := range st.Policies {
			if slices.Contains(p.Policies, pid) {
				return conflict
			}
		}
		return st.remove(pid, typ)
	}
	if r.Method == "DELETE" && kind == "permission" && typ == "scope" {
		return st.remove(pid, typ)
	}
	if !(r.Method == "POST" && pid == "" || r.Method == "PUT" && pid != "") {
		return invalid
	}
	var p policy
	if !decode(r, &p) || p.Name == "" || p.Type != typ || p.Logic != "POSITIVE" || p.Strategy != "UNANIMOUS" {
		return invalid
	}
	p.Owner = owner
	p.Resource = ""
	if kind == "policy" && typ == "group" {
		if len(p.Groups) == 0 || len(p.Users)+len(p.Clients) > 0 {
			return invalid
		}
		for _, g := range p.Groups {
			if g.ID == "" || g.Extend {
				return invalid
			}
		}
	} else if kind == "permission" && typ == "scope" {
		if len(p.Resources) > 1 || len(p.Policies) != 1 || len(p.Scopes) == 0 {
			return invalid
		}
		linked := st.policy(p.Policies[0])
		if linked == nil || linked.Type != "group" {
			return invalid
		}
		allowed := st.Scopes
		if len(p.Resources) == 1 {
			v := st.find(p.Resources[0])
			if v == nil {
				return missing
			}
			allowed = v.Scopes
		}
		for _, sid := range p.Scopes {
			if !hasID(allowed, sid) {
				return invalid
			}
		}
	} else {
		return missing
	}
	return st.save(p, pid)
}
