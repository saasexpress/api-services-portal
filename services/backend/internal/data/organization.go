package data

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (s *Store) OrganizationPair(ctx context.Context, org, unit string) (Unit, Unit, error) {
	var a, b Unit
	err := s.QueryRow(ctx, `select o.name,o.title,u.name,u.title from "Organization" o join "Organization_orgUnits_many" j on o.id=j."Organization_left_id" join "OrganizationUnit" u on u.id=j."OrganizationUnit_right_id" where o.name=$1 and u.name=$2 and o."extSource"='ckan'`, org, unit).Scan(&a.Name, &a.Title, &b.Name, &b.Title)
	return a, b, err
}

func (g Group) Value(key string) string {
	if len(g.Attributes[key]) > 0 {
		return g.Attributes[key][0]
	}
	return ""
}

func (k Keycloak) Assign(ctx context.Context, pat string, g Group, org, unit string, enabled bool) error {
	var clients []struct{ ID, ClientID string }
	if err := call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(k.Client), pat, nil, &clients); err != nil {
		return err
	}
	if len(clients) != 1 || clients[0].ClientID != k.Client {
		return errors.New("unknown resource server")
	}
	base := k.authorizationAdmin() + "/clients/" + clients[0].ID + "/authz/resource-server"
	role := "organization-admin"
	policyName := "group-" + role + "-ca.bc.gov-" + org + "-" + unit + "-policy"
	var policy struct{ ID, Name, Type string }
	if err := call(ctx, "GET", base+"/policy/search?name="+url.QueryEscape(policyName), pat, nil, &policy); err != nil {
		return err
	}
	if policy.ID == "" || policy.Name != policyName || policy.Type != "group" {
		return errors.New("missing organization group policy")
	}
	var resources []struct {
		ID     string `json:"_id"`
		Name   string
		Scopes []struct{ ID, Name string }
	}
	if err := call(ctx, "GET", base+"/resource?name="+url.QueryEscape(g.Name), pat, nil, &resources); err != nil {
		return err
	}
	var rid, scope string
	for _, r := range resources {
		if r.Name == g.Name {
			rid = r.ID
			for _, s := range r.Scopes {
				if s.Name == "Namespace.View" {
					scope = s.ID
				}
			}
		}
	}
	if rid == "" || scope == "" {
		return errors.New("missing namespace view scope")
	}
	name := "Access to '" + g.Name + "' services for role " + role
	var existing []struct{ ID, Name, Type string }
	if err := call(ctx, "GET", base+"/permission?name="+url.QueryEscape(name), pat, nil, &existing); err != nil {
		return err
	}
	method, path := "POST", base+"/permission/scope"
	for _, p := range existing {
		if p.Name == name && p.Type == "scope" {
			method = "PUT"
			path += "/" + p.ID
		}
	}
	perm := map[string]any{"decisionStrategy": "UNANIMOUS", "logic": "POSITIVE", "name": name, "policies": []string{policy.ID}, "resources": []string{rid}, "scopes": []string{scope}, "type": "scope"}
	if err := call(ctx, method, path, pat, perm, nil); err != nil {
		return err
	}
	if g.Attributes == nil {
		g.Attributes = map[string][]string{}
	}
	g.Attributes["org"] = []string{org}
	g.Attributes["org-unit"] = []string{unit}
	g.Attributes["org-enabled"] = []string{strconv.FormatBool(enabled)}
	if g.Value("org-updated-at") == "" {
		g.Attributes["org-updated-at"] = []string{strconv.FormatInt(time.Now().UnixMilli(), 10)}
	}
	return call(ctx, "PUT", k.admin()+"/groups/"+g.ID, pat, g, nil)
}

func (k Keycloak) Admins(ctx context.Context, pat, org, unit string) ([]string, error) {
	path := "/organization-admin/ca.bc.gov/" + url.PathEscape(org) + "/" + url.PathEscape(unit)
	users := []string{}
	seen := map[string]bool{}
	for path != "" {
		var group Group
		if err := call(ctx, "GET", k.admin()+"/group-by-path"+path, pat, nil, &group); err != nil {
			return nil, err
		}
		var members []struct{ Email string }
		if err := call(ctx, "GET", k.admin()+"/groups/"+group.ID+"/members?max=1000", pat, nil, &members); err != nil {
			return nil, err
		}
		for _, m := range members {
			if m.Email != "" && !seen[m.Email] {
				seen[m.Email] = true
				users = append(users, m.Email)
			}
		}
		path = path[:strings.LastIndex(path, "/")]
	}
	return users, nil
}

type Assignment struct {
	Name      string   `json:"name"`
	Unit      string   `json:"orgUnit,omitempty"`
	Enabled   bool     `json:"enabled"`
	Domains   []string `json:"permDomains"`
	UpdatedAt int64    `json:"updatedAt"`
}

func (k Keycloak) Assignments(ctx context.Context, pat, org string) ([]Assignment, error) {
	root, err := k.Group(ctx, pat, "")
	if err != nil {
		return nil, err
	}
	if root.ID == "" || root.Name != "ns" {
		return nil, ErrRequest
	}
	out := []Assignment{}
	for first := 0; ; {
		var groups []Group
		endpoint := k.admin() + "/groups/" + url.PathEscape(root.ID) + "/children?briefRepresentation=false&max=100&first=" + strconv.Itoa(first)
		if err = call(ctx, "GET", endpoint, pat, nil, &groups); err != nil {
			return nil, err
		}
		for _, g := range groups {
			if g.Value("org") != org || g.Value("decommissioned") == "true" {
				continue
			}
			updated, _ := strconv.ParseInt(g.Value("org-updated-at"), 10, 64)
			out = append(out, Assignment{g.Name, g.Value("org-unit"), g.Value("org-enabled") == "true", append([]string{}, g.Attributes["perm-domains"]...), updated})
		}
		if len(groups) < 100 {
			return out, nil
		}
		first += len(groups)
	}
}

func (k Keycloak) MarkNotice(ctx context.Context, pat, ns string) error {
	g, err := k.Group(ctx, pat, ns)
	if err != nil {
		return err
	}
	if g.ID == "" || g.Name != ns || g.Value("org") == "" {
		return ErrRequest
	}
	g.Attributes["org-notice-viewed"] = []string{"true"}
	return call(ctx, "PUT", k.admin()+"/groups/"+url.PathEscape(g.ID), pat, g, nil)
}

func (k Keycloak) Unassign(ctx context.Context, pat string, g Group) error {
	var clients []struct{ ID, ClientID string }
	if err := call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(k.Client), pat, nil, &clients); err != nil {
		return err
	}
	if len(clients) != 1 || clients[0].ClientID != k.Client || clients[0].ID == "" || g.ID == "" {
		return ErrRequest
	}
	base := k.authorizationAdmin() + "/clients/" + url.PathEscape(clients[0].ID) + "/authz/resource-server/permission"
	name := "Access to '" + g.Name + "' services for role organization-admin"
	var policies []struct{ ID, Name, Type string }
	if err := call(ctx, "GET", base+"?name="+url.QueryEscape(name), pat, nil, &policies); err != nil {
		return err
	}
	for _, p := range policies {
		if p.Name != name || p.Type != "scope" || p.ID == "" {
			continue
		}
		if err := call(ctx, "DELETE", base+"/scope/"+url.PathEscape(p.ID), pat, nil, nil); err != nil && err != Status(404) {
			return err
		}
	}
	for _, key := range []string{"org", "org-unit", "org-enabled", "org-notice-viewed", "org-updated-at"} {
		delete(g.Attributes, key)
	}
	return call(ctx, "PUT", k.admin()+"/groups/"+url.PathEscape(g.ID), pat, g, nil)
}
