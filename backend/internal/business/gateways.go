package business

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"html"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/saasexpress/api-services-portal/backend/internal/data"
)

type Gateways struct {
	KC    data.Keycloak
	Store Directory
}

var InvalidGateway = errors.New("invalid gateway")
var Forbidden = errors.New("permission denied")
var Occupied = errors.New("gateway already exists")
var Unsupported = errors.New("unsupported gateway configuration")
var validName = regexp.MustCompile("^[a-z][a-z0-9-]{3,13}[a-z0-9]$")
var validDisplay = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9()_ .'/\-]{2,29}$`)

func (g Gateways) List(ctx context.Context, subject string) ([]map[string]any, error) {
	k := g.KC
	pat, err := k.Login(ctx)
	if err != nil {
		return nil, err
	}
	permissions, err := k.Permissions(ctx, pat, subject, []string{"Namespace.View", "Namespace.Manage", "CredentialIssuer.Admin", "Access.Manage"})
	if err != nil {
		return nil, err
	}
	result := []map[string]any{}
	for _, p := range permissions {
		r, err := k.Resource(ctx, pat, p.ID)
		if err != nil {
			return nil, err
		}
		if r.Type != "namespace" {
			continue
		}
		group, err := k.Group(ctx, pat, r.Name)
		if err != nil {
			return nil, err
		}
		if r.DisplayName == "" {
			r.DisplayName = "Gateway " + r.Name
		}
		var updated any
		if vals := group.Attributes["org-updated-at"]; len(vals) > 0 {
			updated = vals[0]
		}
		result = append(result, map[string]any{"name": r.Name, "id": p.ID, "displayName": r.DisplayName, "orgEnabled": slices.Contains(group.Attributes["org-enabled"], "true"), "orgUpdatedAt": updated})
	}
	return result, nil
}

func (g Gateways) Create(ctx context.Context, u data.Identity, name, display string) (data.Resource, error) {
	if !slices.Contains(u.Roles, "idir-user") {
		return data.Resource{}, Forbidden
	}
	if name == "" {
		name, _ = Identifier("v3", "gateway")
	}
	if display == "" && u.ProviderUsername != "" {
		display = u.ProviderUsername + "'s Gateway"
	}
	if !validName.MatchString(name) || display != "" && !validDisplay.MatchString(display) {
		return data.Resource{}, InvalidGateway
	}
	k := g.KC
	pat, err := k.Login(ctx)
	if err != nil {
		return data.Resource{}, err
	}
	parent, err := k.Group(ctx, pat, "")
	if err != nil {
		return data.Resource{}, err
	}
	if _, err = k.Group(ctx, pat, name); err == nil {
		return data.Resource{}, Occupied
	} else if err != data.Status(404) {
		return data.Resource{}, err
	}
	resource, err := k.Create(ctx, pat, name, display, []string{"Namespace.Manage", "Namespace.View", "GatewayConfig.Publish", "Access.Manage", "Content.Publish", "CredentialIssuer.Admin", "CredentialIssuer.Generate"})
	if err != nil {
		return data.Resource{}, err
	}
	for _, scope := range []string{"Namespace.Manage", "CredentialIssuer.Admin", "GatewayConfig.Publish", "Access.Manage"} {
		if err = k.Grant(ctx, pat, resource.ID, u.Sub, scope); err != nil {
			break
		}
	}
	if err == nil {
		err = k.AddGroup(ctx, pat, parent.ID, name)
	}
	if err != nil {
		return data.Resource{}, errors.Join(err, k.Delete(ctx, pat, resource.ID))
	}
	return resource, g.Store.Activity(ctx, "create", name, u.Name)
}

var GatewayInUse = errors.New("Gateway has dependent services, access requests, consumers or shared issuers")

func (g Gateways) DeleteGateway(ctx context.Context, u data.Identity, subject, name string, force bool) error {
	if !validName.MatchString(name) {
		return InvalidGateway
	}
	k := g.KC
	pat, err := k.Login(ctx)
	if err != nil {
		return err
	}
	permissions, err := k.Permissions(ctx, pat, subject, []string{"Namespace.Manage"})
	if err != nil {
		return err
	}
	for _, p := range permissions {
		if !slices.Contains(p.Scopes, "Namespace.Manage") {
			continue
		}
		r, err := k.Resource(ctx, pat, p.ID)
		if err != nil {
			return err
		}
		if r.Name != name || r.Type != "namespace" {
			continue
		}
		group, err := k.Group(ctx, pat, name)
		if err != nil {
			return err
		}
		if len(group.Attributes["perm-data-plane"]) != 0 {
			return Unsupported
		}
		if !force {
			services, err := k.Services(ctx, name)
			if err != nil {
				return err
			}
			if len(services) > 0 {
				return GatewayInUse
			}
		}
		var remove func(string, string) error
		if force {
			remove = func(client, consumer string) error {
				if consumer == "" || !strings.HasPrefix(client, "sa-"+name+"-") {
					return Forbidden
				}
				return k.DeleteAccount(ctx, pat, p.ID, client, consumer)
			}
		}
		if err = g.Store.RemoveGatewayWithAccounts(ctx, name, os.Getenv("GWA_PROD_ENV_SLUG"), remove, func() error { return k.Decommission(ctx, pat, subject, group) }); err != nil {
			if errors.Is(err, data.ErrRequest) {
				return GatewayInUse
			}
			return err
		}
		if err = k.Delete(ctx, pat, p.ID); err != nil {
			return err
		}
		return g.Store.Activity(ctx, "delete", name, u.Name)
	}
	return Forbidden
}

func rolesFor(provider string, scopes []string) []string {
	roles := []string{}
	for _, pair := range [][2]string{{"Namespace.Manage", "api-owner"}, {"Namespace.View", "provider-user"}, {"CredentialIssuer.Admin", "credential-admin"}, {"CredentialIssuer.Generate", "credential-issuer"}, {"Access.Manage", "access-manager"}, {"Connection.Manage", "connection-manager"}, {"System.Manage", "system-admin"}, {"Subsystem.Manage", "subsystem-manager"}, {"GatewayConfig.Publish", "config-publisher"}, {"GatewayPattern.Publish", "pattern-publisher"}} {
		if slices.Contains(scopes, pair[0]) {
			roles = append(roles, pair[1])
		}
	}
	if provider == "" {
		return append(roles, "portal-user", "developer")
	}
	return append(roles, "portal-user", provider+"-user")
}

func (g Gateways) Switch(ctx context.Context, key, subject, id string, u data.Identity) error {
	scopes := []string{}
	name := ""
	if id != "" {
		permissions, err := g.KC.Access(ctx, subject, id)
		if err != nil {
			return err
		}
		if len(permissions) != 1 || permissions[0].ID != id || len(permissions[0].Scopes) == 0 {
			return Forbidden
		}
		pat, err := g.KC.Login(ctx)
		if err != nil {
			return err
		}
		r, err := g.KC.Resource(ctx, pat, id)
		if err != nil {
			return err
		}
		if r.Type != "namespace" || r.Name == "" {
			return Forbidden
		}
		scopes = permissions[0].Scopes
		name = r.Name
	}
	return g.Store.Switch(ctx, key, u.Sub, name, rolesFor(u.Provider, scopes), scopes)
}

func (g Gateways) Current(ctx context.Context, subject, name, slug string, brief bool) (map[string]any, error) {
	list, err := g.List(ctx, subject)
	if err != nil {
		return nil, err
	}
	for _, row := range list {
		if row["name"] != name {
			continue
		}
		id := row["id"].(string)
		pat, err := g.KC.Login(ctx)
		if err != nil {
			return nil, err
		}
		r, err := g.KC.Resource(ctx, pat, id)
		if err != nil {
			return nil, err
		}
		prod, err := g.Store.EnvironmentID(ctx, slug)
		if err != nil {
			return nil, err
		}
		if brief {
			return map[string]any{"id": id, "name": name, "prodEnvId": prod, "scopes": r.Scopes}, nil
		}
		group, err := g.KC.Group(ctx, pat, name)
		if err != nil {
			return nil, err
		}
		row["prodEnvId"] = prod
		row["scopes"] = r.Scopes
		row["org"] = nil
		row["orgUnit"] = nil
		row["orgAdmins"] = nil
		if org, unit := group.Value("org"), group.Value("org-unit"); org != "" && unit != "" {
			a, b, err := g.Store.OrganizationPair(ctx, org, unit)
			if err != nil {
				return nil, err
			}
			admins, err := g.KC.Admins(ctx, pat, org, unit)
			if err != nil {
				return nil, err
			}
			row["org"] = a
			row["orgUnit"] = b
			row["orgAdmins"] = admins
		}
		row["orgNoticeViewed"] = slices.Contains(group.Attributes["org-notice-viewed"], "true")
		return row, nil
	}
	return nil, Forbidden
}

func (g Gateways) CreateAccount(ctx context.Context, u data.Identity, subject, id, slug string, scopes []string) (map[string]string, error) {
	if u.Namespace == nil || !slices.Contains(u.Roles, "api-owner") || id == "" || len(scopes) == 0 {
		return nil, Forbidden
	}
	permissions, err := g.KC.Access(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	if len(permissions) != 1 || permissions[0].ID != id || !slices.Contains(permissions[0].Scopes, "Namespace.Manage") {
		return nil, Forbidden
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return nil, err
	}
	resource, err := g.KC.Resource(ctx, pat, id)
	if err != nil {
		return nil, err
	}
	if resource.Type != "namespace" || resource.Name != *u.Namespace {
		return nil, Forbidden
	}
	for _, scope := range scopes {
		if !slices.ContainsFunc(resource.Scopes, func(item struct {
			Name string `json:"name"`
		}) bool {
			return item.Name == scope
		}) {
			return nil, Forbidden
		}
	}
	env, err := g.Store.EnvironmentID(ctx, slug)
	if err != nil {
		return nil, err
	}
	suffix, _ := Identifier("v3", "product")
	a := data.Account{ClientID: strings.ToLower("sa-" + resource.Name + "-" + slug + "-" + suffix), Secret: rand.Text() + rand.Text(), Namespace: resource.Name, ResourceID: id, Environment: env, Scopes: scopes}
	err = g.KC.Provision(ctx, pat, a, func(client, consumer string) error { return g.Store.SaveAccount(ctx, a, client, consumer) })
	if err != nil {
		return nil, err
	}
	creds, _ := json.Marshal(map[string]string{"clientId": a.ClientID, "clientSecret": a.Secret, "flow": "client-credentials", "tokenEndpoint": g.KC.Issuer + "/protocol/openid-connect/token"})
	return map[string]string{"id": a.ClientID, "name": a.ClientID, "credentials": string(creds)}, nil
}

func (g Gateways) Manage(ctx context.Context, subject, name string) error {
	if !validName.MatchString(name) {
		return Forbidden
	}
	list, err := g.KC.Access(ctx, subject, name+"#Namespace.Manage")
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Name == name && slices.Contains(p.Scopes, "Namespace.Manage") {
			return nil
		}
	}
	return Forbidden
}

func (g Gateways) Assign(ctx context.Context, subject, name, org, unit string, enabled bool) (bool, error) {
	if !validName.MatchString(name) || strings.ContainsAny(unit+org, "/#") {
		return false, InvalidGateway
	}
	if _, _, err := g.Store.OrganizationPair(ctx, org, unit); err != nil {
		return false, InvalidGateway
	}
	perms, err := g.KC.Access(ctx, subject, "org/"+unit+"#Namespace.Assign")
	if err != nil {
		return false, err
	}
	if !slices.ContainsFunc(perms, func(p data.Permission) bool {
		return p.Name == "org/"+unit && slices.Contains(p.Scopes, "Namespace.Assign")
	}) {
		return false, Forbidden
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return false, err
	}
	group, err := g.KC.Group(ctx, pat, name)
	if err != nil {
		return false, err
	}
	if group.Value("decommissioned") == "true" || group.Value("org") != "" && group.Value("org") != org || group.Value("org-unit") != "" && group.Value("org-unit") != unit {
		return false, Occupied
	}
	if group.Value("org") == org && group.Value("org-unit") == unit && group.Value("org-enabled") == strconv.FormatBool(enabled) {
		return false, nil
	}
	if err = g.KC.Assign(ctx, pat, group, org, unit, enabled); err != nil {
		return false, err
	}
	return true, g.Store.GatewayEvent(ctx, name, auditActor(subject), "assigned", "organization unit", unit)
}

func (g Gateways) View(ctx context.Context, token, ns string) error {
	if !validName.MatchString(ns) {
		return Forbidden
	}
	perms, err := g.KC.Access(ctx, token, ns)
	if err != nil {
		return err
	}
	for _, p := range perms {
		if p.Name == ns && (slices.Contains(p.Scopes, "Namespace.View") || slices.Contains(p.Scopes, "Namespace.Manage")) {
			return nil
		}
	}
	return Forbidden
}

func (g Gateways) Profile(ctx context.Context, token, ns, slug string) (map[string]any, error) {
	if err := g.View(ctx, token, ns); err != nil {
		return nil, err
	}
	profile, err := g.Current(ctx, token, ns, slug, false)
	if err != nil {
		return nil, err
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return nil, err
	}
	group, err := g.KC.Group(ctx, pat, ns)
	if err != nil {
		return nil, err
	}
	delete(profile, "id")
	delete(profile, "prodEnvId")
	delete(profile, "orgNoticeViewed")
	profile["permDomains"] = append([]string{}, group.Attributes["perm-domains"]...)
	profile["permDataPlane"] = group.Value("perm-data-plane")
	profile["permProtectedNs"] = group.Value("perm-protected-ns")
	profile["permRoutePaths"] = append([]string{}, group.Attributes["perm-route-paths"]...)
	return profile, nil
}

func (g Gateways) Links(ctx context.Context, ns string) ([]map[string]string, error) {
	services, err := g.KC.Services(ctx, ns)
	if err != nil {
		return nil, err
	}
	links := []map[string]string{}
	seen := map[string]bool{}
	for _, svc := range services {
		routes, err := g.KC.Routes(ctx, svc.ID)
		if err != nil {
			return nil, err
		}
		for _, route := range routes {
			for _, host := range route.Hosts {
				if !seen[host] {
					links = append(links, map[string]string{"type": "route-host", "host": "https://" + host})
					seen[host] = true
				}
			}
		}
	}
	return links, nil
}

func (g Gateways) DeleteAccount(ctx context.Context, token, ns, id, slug string) error {
	if !validName.MatchString(ns) || slug == "" {
		return Forbidden
	}
	permissions, err := g.KC.Access(ctx, token, ns+"#Namespace.Manage")
	if err != nil {
		return err
	}
	for _, p := range permissions {
		if p.Name != ns || p.ID == "" || !slices.Contains(p.Scopes, "Namespace.Manage") {
			continue
		}
		pat, err := g.KC.Login(ctx)
		if err != nil {
			return err
		}
		return g.Store.DeleteAccount(ctx, ns, id, slug, func(name, consumer string) error {
			if !strings.HasPrefix(name, "sa-"+ns+"-") || consumer == "" {
				return Forbidden
			}
			return g.KC.DeleteAccount(ctx, pat, p.ID, name, consumer)
		})
	}
	return Forbidden
}

func (g Gateways) MigrateIdentity(ctx context.Context, u data.Identity) error {
	if u.Provider == "" || u.ProviderUsername == "" || u.ProviderGUID == "" || u.Sub == "" {
		return nil
	}
	previous := strings.ToLower(u.ProviderUsername + "@" + u.Provider)
	if strings.EqualFold(previous, u.Username) {
		return nil
	}
	return g.Store.RenameIdentity(ctx, previous, u, func() error { return g.KC.TransferIdentity(ctx, previous, u) })
}

func (g Gateways) Rename(ctx context.Context, token, ns, display string) error {
	if !validDisplay.MatchString(display) || !validName.MatchString(ns) {
		return InvalidGateway
	}
	perms, err := g.KC.Access(ctx, token, ns+"#Namespace.Manage")
	if err != nil {
		return err
	}
	for _, p := range perms {
		if p.Name == ns && slices.Contains(p.Scopes, "Namespace.Manage") {
			pat, err := g.KC.Login(ctx)
			if err != nil {
				return err
			}
			return g.KC.Rename(ctx, pat, p.ID, ns, display)
		}
	}
	return Forbidden
}

// RequestAssignment lets a gateway manager request review. Only organization
// administrators can approve it, through Assign.
func (g Gateways) RequestAssignment(ctx context.Context, token, ns, org, unit string) error {
	if err := g.Manage(ctx, token, ns); err != nil {
		return err
	}
	if org == "" || unit == "" || strings.ContainsAny(org+unit, "/#") {
		return InvalidGateway
	}
	if _, _, err := g.Store.OrganizationPair(ctx, org, unit); err != nil {
		return InvalidGateway
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return err
	}
	group, err := g.KC.Group(ctx, pat, ns)
	if err != nil {
		return err
	}
	if group.Value("decommissioned") == "true" {
		return Forbidden
	}
	if group.Value("org") == org && group.Value("org-unit") == unit {
		return nil
	}
	if group.Value("org") != "" || group.Value("org-unit") != "" {
		return Occupied
	}
	if err = g.KC.Assign(ctx, pat, group, org, unit, false); err != nil {
		return err
	}
	if os.Getenv("EMAIL_ENABLED") == "true" {
		recipients, err := g.KC.Admins(ctx, pat, org, unit)
		if err == nil {
			for _, email := range recipients {
				data.Notify(ctx, email, "New Namespace Approval - "+ns, "<p>Dear administrator,</p><p>You are identified as an organization administrator for "+html.EscapeString(org)+". Please review the assignment of "+html.EscapeString(ns)+" to "+html.EscapeString(unit)+".</p><p>APS Team</p>")
			}
		}
	}
	return nil
}

func (g Gateways) ContentAccess(ctx context.Context, token, ns string, read bool) error {
	if read {
		return g.View(ctx, token, ns)
	}
	if !validName.MatchString(ns) {
		return Forbidden
	}
	perms, err := g.KC.Access(ctx, token, ns+"#Content.Publish")
	if err != nil {
		return err
	}
	for _, p := range perms {
		if p.Name == ns && slices.Contains(p.Scopes, "Content.Publish") {
			return nil
		}
	}
	return Forbidden
}

func GatewayValidation(name, display string) string {
	if name != "" && !validName.MatchString(name) {
		return "Gateway ID must be between 5 and 15 lowercase alpha-numeric characters and start with a letter."
	}
	if display != "" && !validDisplay.MatchString(display) {
		return `Display name must be between 3 and 30 characters, starting with an alpha-numeric character, and can only use special characters "-()_ .'/".`
	}
	return ""
}
