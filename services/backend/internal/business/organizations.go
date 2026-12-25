package business

import (
	"context"
	"encoding/json"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"regexp"
	"slices"
	"strings"
)

var organizationName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (g Gateways) OrganizationToken(ctx context.Context, token, org, scope string) (string, error) {
	if token == "" || !organizationName.MatchString(org) {
		return "", Forbidden
	}
	resource := "org/" + org
	perms, err := g.KC.Access(ctx, token, resource+"#"+scope)
	if err != nil {
		return "", err
	}
	for _, p := range perms {
		if p.Name == resource && slices.Contains(p.Scopes, scope) {
			return g.KC.Login(ctx)
		}
	}
	return "", Forbidden
}
func (g Gateways) Unassign(ctx context.Context, token, org, unit, ns string) (bool, error) {
	if !validName.MatchString(ns) {
		return false, InvalidGateway
	}
	pat, err := g.OrganizationToken(ctx, token, unit, "Namespace.Assign")
	if err != nil {
		return false, err
	}
	if _, _, err = g.Store.OrganizationPair(ctx, org, unit); err != nil {
		return false, InvalidGateway
	}
	group, err := g.KC.Group(ctx, pat, ns)
	if err != nil {
		return false, err
	}
	if group.Name != ns || group.Value("org") != org || group.Value("org-unit") != unit {
		return false, nil
	}
	return true, g.KC.Unassign(ctx, pat, group)
}
func (g Gateways) MarkNotice(ctx context.Context, token, ns string) error {
	if err := g.Manage(ctx, token, ns); err != nil {
		return err
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return err
	}
	return g.KC.MarkNotice(ctx, pat, ns)
}

type orgPermission struct {
	Resource string   `json:"resource"`
	Scopes   []string `json:"scopes"`
}
type orgRole struct {
	Name        string          `json:"name"`
	Permissions []orgPermission `json:"permissions"`
}
type orgRoles struct {
	Name   string    `json:"name"`
	Parent string    `json:"parent"`
	Roles  []orgRole `json:"roles"`
}

// Group roles follow the same definitions returned by the Portal roles endpoint.
func OrganizationRoles(access data.OrganizationAccess) (any, error) {
	var definitions map[string]struct {
		Permissions []struct {
			ResourceType string
			Scopes       []string
		}
	}
	if err := json.Unmarshal(Roles, &definitions); err != nil {
		return nil, err
	}
	result := orgRoles{Name: access.Name, Parent: access.Parent, Roles: []orgRole{}}
	for _, name := range []string{"organization-admin", "system-admin"} {
		if access.Groups[name] == "" {
			continue
		}
		role := orgRole{Name: name}
		for _, p := range definitions[name].Permissions {
			if p.ResourceType != "organization" {
				continue
			}
			slices.Sort(p.Scopes)
			role.Permissions = append(role.Permissions, orgPermission{"org/" + access.Name, p.Scopes})
		}
		result.Roles = append(result.Roles, role)
	}
	return result, nil
}

func (g Gateways) SaveOrganization(ctx context.Context, token, root string, record data.OrgRecord) (string, bool, error) {
	if root != "ca.bc.gov" {
		return "", false, Forbidden
	}
	if _, err := g.OrganizationToken(ctx, token, root, "GroupAccess.Manage"); err != nil {
		return "", false, err
	}
	seen := map[string]bool{}
	for _, item := range append([]data.OrgRecord{record}, record.OrgUnits...) {
		if !organizationName.MatchString(item.Name) || item.Title == "" || seen[item.Name] || item.Name == root || !slices.Contains([]string{"", "ckan", "custom", "internal"}, item.ExtSource) {
			return "", false, InvalidGateway
		}
		seen[item.Name] = true
	}
	return g.Store.WriteOrganization(ctx, record)
}

func (g Gateways) PublishPublic(ctx context.Context, ns, token string, p data.PublicProduct) (string, bool, error) {
	if p.Name == "" || p.AppID != "" {
		return "", false, Unsupported
	}
	p.AppID, _ = Identifier("v3", "product")
	seen := map[string]bool{}
	for i, e := range p.Environments {
		if e.Name == "" || seen[e.Name] || e.Active && p.Dataset == "" || e.AppID != "" || len(e.Services) != 0 || (e.Flow == "client-credentials") != (e.CredentialIssuer != "") || (e.Flow != "public" && (e.Active || e.Flow != "kong-api-key-only" && e.Flow != "kong-api-key-acl" && e.Flow != "client-credentials" && e.Flow != "protected-externally")) {
			return "", false, Unsupported
		}
		seen[e.Name] = true
		p.Environments[i].AppID, _ = Identifier("v3", "environment")
	}
	var org, unit string
	if p.Dataset != "" {
		pat, err := g.KC.Login(ctx)
		if err != nil {
			return "", false, err
		}
		group, err := g.KC.Group(ctx, pat, ns)
		if err != nil {
			return "", false, err
		}
		org, unit = group.Value("org"), group.Value("org-unit")
		if group.Value("org-enabled") != "true" || org == "" || unit == "" {
			return "", false, Forbidden
		}
	}
	id, created, err := g.Store.PublishPublic(ctx, ns, org, unit, p)
	if err == nil {
		action := "updated"
		if created {
			action = "created"
		}
		err = g.Store.GatewayEvent(ctx, ns, auditActor(token), action, "product", p.Name)
	}
	return id, created, err
}

func (g Gateways) UpdateMembers(ctx context.Context, pat, org string, desired data.OrganizationAccess) error {
	if desired.Members == nil || !organizationName.MatchString(desired.Name) {
		return InvalidGateway
	}
	if org != desired.Name {
		if org != "ca.bc.gov" {
			return Forbidden
		}
		if desired.Parent == "/ca.bc.gov" {
			if _, err := g.Store.Units(ctx, desired.Name); err != nil {
				return InvalidGateway
			}
		} else {
			parent, valid := strings.CutPrefix(desired.Parent, "/ca.bc.gov/")
			if !valid || !organizationName.MatchString(parent) {
				return InvalidGateway
			}
			if _, _, err := g.Store.OrganizationPair(ctx, parent, desired.Name); err != nil {
				return InvalidGateway
			}
		}
		if err := g.KC.ProvisionOrganization(ctx, pat, desired.Parent, desired.Name); err != nil {
			return err
		}
	}
	current, err := g.KC.OrganizationAccess(ctx, pat, desired.Name)
	if err != nil {
		return err
	}
	if err = g.KC.SyncMembers(ctx, pat, current, desired); err != nil {
		return err
	}
	after, err := g.KC.OrganizationAccess(ctx, pat, desired.Name)
	if err != nil {
		return err
	}
	beforeRoles, afterRoles := map[string][]string{}, map[string][]string{}
	for _, m := range current.Members {
		beforeRoles[m.Member.Username] = m.Roles
	}
	for _, m := range after.Members {
		afterRoles[m.Member.Username] = m.Roles
	}
	for user := range beforeRoles {
		if _, ok := afterRoles[user]; !ok {
			afterRoles[user] = nil
		}
	}
	for user, roles := range afterRoles {
		var diff []string
		for _, r := range roles {
			if !slices.Contains(beforeRoles[user], r) {
				diff = append(diff, "[+] "+r)
			}
		}
		for _, r := range beforeRoles[user] {
			if !slices.Contains(roles, r) {
				diff = append(diff, "[-] "+r)
			}
		}
		if len(diff) > 0 {
			if err = g.Store.SDXEvent(ctx, desired.Name, "OrganizationAccess", "updated", map[string]any{"subject": user, "roles": strings.Join(diff, ", ")}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}
