package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type ref struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Extend bool   `json:"extendChildren,omitempty"`
}

type resource struct {
	ID      string   `json:"_id"`
	Name    string   `json:"name"`
	Display string   `json:"displayName,omitempty"`
	Type    string   `json:"type"`
	URIs    []string `json:"uris"`
	Icon    string   `json:"icon_uri,omitempty"`
	Owner   ref      `json:"owner"`
	Managed bool     `json:"ownerManagedAccess"`
	Scopes  []ref    `json:"resource_scopes"`
}

type grant struct {
	ID            string `json:"id"`
	Resource      string `json:"resource"`
	Requester     string `json:"requester"`
	Granted       bool   `json:"granted"`
	Scope         string `json:"scope"`
	ScopeName     string `json:"scopeName"`
	ResourceName  string `json:"resourceName"`
	RequesterName string `json:"requesterName"`
	Owner         string `json:"owner"`
	OwnerName     string `json:"ownerName"`
}

type policy struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Logic       string   `json:"logic"`
	Strategy    string   `json:"decisionStrategy"`
	Owner       string   `json:"owner"`
	Resource    string   `json:"resource,omitempty"`
	Scopes      []string `json:"scopes"`
	Clients     []string `json:"clients,omitempty"`
	Users       []string `json:"users,omitempty"`
	Groups      []ref    `json:"groups,omitempty"`
	Resources   []string `json:"resources,omitempty"`
	Policies    []string `json:"policies,omitempty"`
}

type state struct {
	Resources []resource
	Scopes    []ref
	Grants    []grant
	Policies  []policy
}

func decode(r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func page[T any](q url.Values, items []T) result {
	first, max := 0, len(items)
	var err error
	if q.Has("first") {
		first, err = strconv.Atoi(q.Get("first"))
		if err != nil || first < 0 {
			return invalid
		}
	}
	if q.Has("max") {
		max, err = strconv.Atoi(q.Get("max"))
		if err != nil || max < 0 {
			return invalid
		}
	}
	first = min(first, len(items))
	return ok(append([]T{}, items[first:first+min(max, len(items)-first)]...))
}

func match(q url.Values, key, v string) bool { return q.Get(key) == "" || q.Get(key) == v }
func contains(q url.Values, v string) bool {
	return strings.Contains(strings.ToLower(v), strings.ToLower(q.Get("name")))
}

func scope(scopes []ref, name string) ref {
	for _, v := range scopes {
		if v.Name == name {
			return v
		}
	}
	return ref{}
}

func (st *state) find(rid string) *resource {
	for i := range st.Resources {
		if st.Resources[i].ID == rid {
			return &st.Resources[i]
		}
	}
	return nil
}

func (st *state) route(r *http.Request, admin bool, owner string) result {
	path := r.PathValue("path")
	kind, key, _ := strings.Cut(path, "/")
	if admin {
		return st.admin(r, kind, key, owner)
	}
	switch kind {
	case "resource_set":
		return st.resources(r, key, owner, false)
	case "permission":
		if key == "ticket" || strings.HasPrefix(key, "ticket/") {
			return st.permissions(r, strings.TrimPrefix(strings.TrimPrefix(key, "ticket"), "/"))
		}
	case "uma-policy":
		return st.uma(r, key, owner)
	}
	return missing
}

func (st *state) resources(r *http.Request, key, owner string, admin bool) result {
	q := r.URL.Query()
	current := st.find(key)
	if key != "" && current == nil {
		return missing
	}
	switch r.Method {
	case "GET":
		if current != nil {
			return ok(current)
		}
		ids := []string{}
		rows := []any{}
		for _, v := range st.Resources {
			if !match(q, "owner", v.Owner.ID) || !match(q, "type", v.Type) || !contains(q, v.Name) || q.Get("exactName") == "true" && !match(q, "name", v.Name) {
				continue
			}
			if q.Get("uri") != "" && !slices.Contains(v.URIs, q.Get("uri")) || q.Get("scope") != "" && scope(v.Scopes, q.Get("scope")).ID == "" {
				continue
			}
			ids = append(ids, v.ID)
			if admin {
				rows = append(rows, struct {
					resource
					AdminScopes []ref `json:"scopes"`
				}{v, v.Scopes})
			} else if q.Get("deep") == "true" {
				rows = append(rows, v)
			}
		}
		if admin || q.Get("deep") == "true" {
			return page(q, rows)
		}
		return page(q, ids)
	case "DELETE":
		if current == nil {
			return invalid
		}
		st.Resources = slices.DeleteFunc(st.Resources, func(v resource) bool { return v.ID == key })
		st.Grants = slices.DeleteFunc(st.Grants, func(g grant) bool { return g.Resource == key })
		st.Policies = slices.DeleteFunc(st.Policies, func(p policy) bool { return p.Resource == key || slices.Contains(p.Resources, key) })
		return done
	case "POST", "PUT":
		var body struct {
			resource
			Create []string `json:"resource_scopes"`
			Update []string `json:"scopes"`
		}
		if !decode(r, &body) || body.Name == "" || body.Type == "" || (r.Method == "POST") != (key == "") {
			return invalid
		}
		v := body.resource
		for _, other := range st.Resources {
			if other.ID != key && other.Name == v.Name {
				return conflict
			}
		}
		names := body.Create
		if current != nil {
			names = body.Update
			v.Owner = current.Owner
		} else if v.Owner.ID == "" {
			v.Owner = ref{ID: owner}
		}
		v.Scopes = []ref{}
		for _, name := range names {
			if name == "" || scope(v.Scopes, name).ID != "" {
				return invalid
			}
			sc := scope(st.Scopes, name)
			if sc.ID == "" {
				sc = ref{ID: id(), Name: name}
				st.Scopes = append(st.Scopes, sc)
			}
			v.Scopes = append(v.Scopes, sc)
		}
		if current == nil {
			v.ID = id()
			st.Resources = append(st.Resources, v)
			return created(v)
		}
		v.ID = key
		*current = v
		st.Grants = slices.DeleteFunc(st.Grants, func(g grant) bool { return g.Resource == key && scope(v.Scopes, g.ScopeName).ID == "" })
		for i, g := range st.Grants {
			if g.Resource == key {
				st.Grants[i].ResourceName = v.Name
			}
		}
		for i, p := range st.Policies {
			if p.Resource == key {
				st.Policies[i].Scopes = slices.DeleteFunc(p.Scopes, func(n string) bool { return scope(v.Scopes, n).ID == "" })
			}
			if slices.Contains(p.Resources, key) {
				st.Policies[i].Scopes = slices.DeleteFunc(p.Scopes, func(s string) bool { return !hasID(v.Scopes, s) })
			}
		}
		return done
	}
	return missing
}

func (st *state) permissions(r *http.Request, key string) result {
	q := r.URL.Query()
	var update grant
	if r.Method == "PUT" {
		if key != "" || !decode(r, &update) || update.ID == "" {
			return invalid
		}
		key = update.ID
	}
	var rows []grant
	for i, g := range st.Grants {
		if key != "" {
			if key != g.ID {
				continue
			}
			switch r.Method {
			case "GET":
				return ok(g)
			case "DELETE":
				st.Grants = slices.Delete(st.Grants, i, i+1)
				return done
			case "PUT":
				if g.Resource != update.Resource || g.Requester != update.Requester || g.ScopeName != update.ScopeName {
					return invalid
				}
				st.Grants[i].Granted = update.Granted
				return done
			}
		}
		if match(q, "resourceId", g.Resource) && match(q, "scopeId", g.Scope) && match(q, "owner", g.Owner) && match(q, "requester", g.Requester) && match(q, "granted", strconv.FormatBool(g.Granted)) {
			rows = append(rows, g)
		}
	}
	if key == "" && r.Method == "GET" {
		return page(q, rows)
	}
	return missing
}

func (st *state) addGrant(g grant) result {
	v := st.find(g.Resource)
	if v == nil {
		return missing
	}
	sc := scope(v.Scopes, g.ScopeName)
	if sc.ID == "" {
		return invalid
	}
	for _, old := range st.Grants {
		if old.Resource == g.Resource && old.Requester == g.Requester && old.Scope == sc.ID {
			return conflict
		}
	}
	g.ID = id()
	g.Scope = sc.ID
	g.ResourceName = v.Name
	g.Owner = v.Owner.ID

	st.Grants = append(st.Grants, g)
	return created(g)
}
