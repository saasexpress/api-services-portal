package main

import (
	"fmt"
	"slices"
	"strings"
)

// Wire format of authz_state.data. Keep this in sync with src/state.go.
// Seed-only presentation fields are accepted so pristine tenant backups can be restored.
type ref struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Extend  bool   `json:"extendChildren,omitempty"`
	Display string `json:"displayName,omitempty"`
	Icon    string `json:"iconUri,omitempty"`
}
type resource struct {
	ID         string              `json:"_id"`
	Name       string              `json:"name"`
	Display    string              `json:"displayName,omitempty"`
	Type       string              `json:"type"`
	URIs       []string            `json:"uris"`
	Icon       string              `json:"icon_uri,omitempty"`
	Owner      ref                 `json:"owner"`
	Managed    bool                `json:"ownerManagedAccess"`
	Scopes     []ref               `json:"resource_scopes"`
	Attributes map[string][]string `json:"attributes,omitempty"`
}
type grant struct {
	ID            string `json:"id"`
	Resource      string `json:"resource"`
	Requester     string `json:"requester"`
	Granted       *bool  `json:"granted"`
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
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"`
	Logic       string   `json:"logic"`
	Strategy    string   `json:"decisionStrategy"`
	Owner       string   `json:"owner,omitempty"`
	Resource    string   `json:"resource,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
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

func (s state) empty() bool { return len(s.Resources)+len(s.Scopes)+len(s.Grants)+len(s.Policies) == 0 }
func (s state) summary() string {
	pending := 0
	for _, g := range s.Grants {
		if !*g.Granted {
			pending++
		}
	}
	return fmt.Sprintf("%d resources, %d scopes, %d grants (%d pending), %d policies", len(s.Resources), len(s.Scopes), len(s.Grants), pending, len(s.Policies))
}

func identifier(id string) bool {
	return strings.TrimSpace(id) != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/?#")
}

func (s state) validate() error {
	names := map[string]bool{}
	scopes := map[string]string{}
	for _, sc := range s.Scopes {
		if !identifier(sc.ID) || sc.Name == "" || names[sc.Name] || scopes[sc.ID] != "" {
			return fmt.Errorf("missing or duplicate scope %q", sc.ID)
		}
		names[sc.Name] = true
		scopes[sc.ID] = sc.Name
	}
	names = map[string]bool{}
	resources := map[string]resource{}
	for _, v := range s.Resources {
		if !identifier(v.ID) || v.Name == "" || v.Type == "" || v.Owner.ID == "" || names[v.Name] || resources[v.ID].ID != "" {
			return fmt.Errorf("incomplete or duplicate resource %q", v.ID)
		}
		if len(v.Attributes) > 0 {
			return fmt.Errorf("resource %s has unsupported attributes", v.ID)
		}
		names[v.Name] = true
		resources[v.ID] = v
		seen := map[string]bool{}
		for _, sc := range v.Scopes {
			if sc.Name == "" || scopes[sc.ID] != sc.Name || seen[sc.ID] {
				return fmt.Errorf("resource %s has invalid scope %q", v.ID, sc.ID)
			}
			seen[sc.ID] = true
		}
	}
	ids := map[string]bool{}
	bindings := map[[3]string]bool{}
	for _, g := range s.Grants {
		v := resources[g.Resource]
		key := [3]string{g.Resource, g.Requester, g.Scope}
		if !identifier(g.ID) || ids[g.ID] || bindings[key] || g.Granted == nil || g.Requester == "" || g.RequesterName == "" || v.ID == "" || g.ResourceName != v.Name || v.Owner.ID != g.Owner || g.ScopeName != scopes[g.Scope] || !v.hasScope(g.Scope) {
			return fmt.Errorf("incomplete, duplicate or dangling grant %q", g.ID)
		}
		ids[g.ID] = true
		bindings[key] = true
	}
	types := map[string]string{}
	keys := map[[2]string]bool{}
	for _, p := range s.Policies {
		key := [2]string{p.Resource, p.Name}
		if !identifier(p.ID) || p.Name == "" || types[p.ID] != "" || keys[key] || p.Logic != "POSITIVE" || (p.Strategy != "UNANIMOUS" && p.Strategy != "AFFIRMATIVE") {
			return fmt.Errorf("unsupported logic, missing fields or duplicate policy %q", p.ID)
		}
		types[p.ID] = p.Type
		keys[key] = true
	}
	for _, p := range s.Policies {
		invalid := fmt.Errorf("unsupported or invalid %s policy %s (%s)", p.Type, p.ID, p.Name)
		if slices.Contains(p.Users, "") || slices.Contains(p.Clients, "") {
			return invalid
		}
		if p.Type != "scope" && len(p.Policies)+len(p.Resources) > 0 {
			return invalid
		}
		if p.Type != "uma" && p.Resource != "" {
			return invalid
		}
		switch p.Type {
		case "group":
			if len(p.Groups) == 0 || len(p.Users)+len(p.Clients) > 0 {
				return invalid
			}
			for _, g := range p.Groups {
				if !identifier(g.ID) || g.Extend {
					return invalid
				}
			}
		case "user":
			if len(p.Users) == 0 || len(p.Groups)+len(p.Clients) > 0 {
				return invalid
			}
		case "client":
			if len(p.Clients) == 0 || len(p.Groups)+len(p.Users) > 0 {
				return invalid
			}
		case "scope":
			if len(p.Policies) != 1 || len(p.Resources) > 1 || len(p.Users)+len(p.Groups)+len(p.Clients) > 0 {
				return invalid
			}
			switch types[p.Policies[0]] {
			case "group", "user", "client":
			default:
				return invalid
			}
			if len(p.Resources) > 0 && resources[p.Resources[0]].ID == "" {
				return invalid
			}
			for _, sid := range p.Scopes {
				if scopes[sid] == "" || len(p.Resources) > 0 && !resources[p.Resources[0]].hasScope(sid) {
					return invalid
				}
			}
		case "uma":
			v := resources[p.Resource]
			if v.ID == "" || len(p.Groups) > 0 || (len(p.Users) == 0) == (len(p.Clients) == 0) {
				return invalid
			}
			for _, name := range p.Scopes {
				if !slices.ContainsFunc(v.Scopes, func(sc ref) bool { return sc.Name == name }) {
					return invalid
				}
			}
		default:
			return invalid
		}
	}
	return nil
}
func (v resource) hasScope(id string) bool {
	return slices.ContainsFunc(v.Scopes, func(sc ref) bool { return sc.ID == id })
}
