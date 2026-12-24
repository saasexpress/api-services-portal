package data

import (
	"context"
	"io"
	"net/url"
	"strings"
)

// Provision an existing catalogue branch under the root administrator's
// authority. Reuse the role groups on retries and never replace an unrelated
// resource or policy with a similar name.
func (k Keycloak) ProvisionOrganization(ctx context.Context, pat, parent, name string) error {
	var clients []struct{ ID, ClientID string }
	if err := call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(k.Client), pat, nil, &clients); err != nil {
		return err
	}
	if len(clients) != 1 || clients[0].ClientID != k.Client || clients[0].ID == "" {
		return ErrRequest
	}
	base := k.authorizationAdmin() + "/clients/" + url.PathEscape(clients[0].ID) + "/authz/resource-server"
	resource := "org/" + name
	var resources []Resource
	if err := call(ctx, "GET", base+"/resource?name="+url.QueryEscape(resource), pat, nil, &resources); err != nil {
		return err
	}
	var rid string
	for _, r := range resources {
		if r.Name == resource {
			if r.Type != "organization" || r.ID == "" || rid != "" {
				return ErrRequest
			}
			rid = r.ID
		}
	}
	if rid == "" {
		var created Resource
		body := map[string]any{"name": resource, "type": "organization", "resource_scopes": []string{"GroupAccess.Manage", "Namespace.Assign", "Dataset.Manage", "System.Manage"}}
		if err := call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/resource_set", pat, body, &created); err != nil {
			return err
		}
		rid = created.ID
		if rid == "" {
			return ErrRequest
		}
	}
	return k.provisionRoles(ctx, pat, base, resource, rid, parent, name, map[string][]string{"organization-admin": {"GroupAccess.Manage", "Namespace.Assign", "Dataset.Manage"}, "system-admin": {"System.Manage"}}, "")
}
func (k Keycloak) provisionRoles(ctx context.Context, pat, base, resource, rid, parent, name string, roles map[string][]string, subject string) error {
	// Cedar admin permissions reference the scope IDs on this resource.
	if k.AuthzIssuer != "" {
		r, err := k.Resource(ctx, pat, rid)
		if err != nil {
			return err
		}
		if r.ID != rid || r.Name != resource {
			return ErrRequest
		}
		ids := make(map[string]string)
		for _, scope := range r.Scopes {
			ids[scope.Name] = scope.ID
		}
		mapped := make(map[string][]string)
		for role, names := range roles {
			for _, name := range names {
				if ids[name] == "" {
					return ErrRequest
				}
				mapped[role] = append(mapped[role], ids[name])
			}
		}
		roles = mapped
	}
	for role, scopes := range roles {
		path := "/" + role + parent
		var ancestors []map[string]any
		for _, part := range strings.Split(strings.TrimPrefix(path+"/"+name, "/"), "/") {
			var group Group
			branch := "/" + part
			if len(ancestors) > 0 {
				branch = ancestors[len(ancestors)-1]["path"].(string) + branch
			}
			err := call(ctx, "GET", k.admin()+"/group-by-path"+branch, pat, nil, &group)
			if err == Status(404) && len(ancestors) == 0 && subject != "" {
				if err = call(ctx, "POST", k.admin()+"/groups", pat, map[string]string{"name": role}, nil); err != nil && err != Status(409) {
					return err
				}
				err = call(ctx, "GET", k.admin()+"/group-by-path"+branch, pat, nil, &group)
			}
			if err == Status(404) && len(ancestors) > 0 {
				parentID := ancestors[len(ancestors)-1]["id"].(string)
				if err = k.AddGroup(ctx, pat, parentID, part); err != nil && err != Status(409) {
					return err
				}
				err = call(ctx, "GET", k.admin()+"/group-by-path"+branch, pat, nil, &group)
			}
			if err != nil {
				return err
			}
			if group.ID == "" || group.Name != part {
				return ErrRequest
			}
			ancestors = append(ancestors, map[string]any{"id": group.ID, "path": branch, "extendChildren": false})
		}
		if subject != "" {
			ancestors = ancestors[len(ancestors)-1:]
			groupID := ancestors[len(ancestors)-1]["id"].(string)
			if err := call(ctx, "PUT", k.admin()+"/users/"+url.PathEscape(subject)+"/groups/"+url.PathEscape(groupID), pat, nil, nil); err != nil {
				return err
			}
		}
		policyName := "group-" + strings.ReplaceAll(strings.TrimPrefix(path+"/"+name, "/"), "/", "-") + "-policy"
		var policy struct{ ID, Name, Type string }
		err := call(ctx, "GET", base+"/policy/search?name="+url.QueryEscape(policyName), pat, nil, &policy)
		if err == Status(404) || err == io.EOF {
			body := map[string]any{"name": policyName, "type": "group", "groups": ancestors, "logic": "POSITIVE", "decisionStrategy": "UNANIMOUS"}
			err = call(ctx, "POST", base+"/policy/group", pat, body, &policy)
		}
		if err != nil {
			return err
		}
		if policy.ID == "" || policy.Name != policyName || policy.Type != "group" {
			return ErrRequest
		}
		permission := "Access to '" + resource + "' services for role " + role
		var existing []Policy
		if err = call(ctx, "GET", base+"/permission?name="+url.QueryEscape(permission), pat, nil, &existing); err != nil {
			return err
		}
		exists := false
		for _, p := range existing {
			if p.Name == permission {
				if p.Type != "scope" {
					return ErrRequest
				}
				exists = true
			}
		}
		if !exists {
			body := map[string]any{"name": permission, "type": "scope", "decisionStrategy": "UNANIMOUS", "logic": "POSITIVE", "resources": []string{rid}, "scopes": scopes, "policies": []string{policy.ID}}
			if err = call(ctx, "POST", base+"/permission/scope", pat, body, nil); err != nil {
				return err
			}
		}
	}
	return nil
}
