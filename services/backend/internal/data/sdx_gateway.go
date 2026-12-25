package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
)

type EdgeGateway struct {
	ID, Org, Runtime, Subsystem, ClientID, Display string
	Domains                                        []string
}

func (k Keycloak) RegisterEdge(ctx context.Context, pat, sub string, g EdgeGateway) (err error) {
	root, err := k.Group(ctx, pat, "")
	if err != nil {
		return err
	}
	if _, err = k.Group(ctx, pat, g.ID); err == nil {
		return Status(409)
	} else if err != Status(404) {
		return err
	}
	var clients []struct{ ID, ClientID string }
	if err = call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(k.Client), pat, nil, &clients); err != nil {
		return err
	}
	if len(clients) != 1 || clients[0].ClientID != k.Client || clients[0].ID == "" {
		return ErrRequest
	}
	base := k.authorizationAdmin() + "/clients/" + url.PathEscape(clients[0].ID) + "/authz/resource-server"
	res, err := k.Create(ctx, pat, g.ID, g.Display, []string{"Namespace.Manage", "Namespace.View", "GatewayConfig.Publish", "Access.Manage", "Content.Publish", "CredentialIssuer.Admin", "CredentialIssuer.Generate", "Connection.Manage", "GatewayPattern.Publish", "Subsystem.Manage"})
	if err != nil {
		return err
	}
	var group Group
	defer func() {
		if err != nil {
			clean := context.WithoutCancel(ctx)
			err = errors.Join(err, k.Delete(clean, pat, res.ID))
			if group.ID != "" {
				err = errors.Join(err, call(clean, "DELETE", k.admin()+"/groups/"+url.PathEscape(group.ID), pat, nil, nil))
			}
		}
	}()
	provisioner := os.Getenv("SDX_PROVISIONER_CLIENT_ID")
	if provisioner == "" {
		provisioner = "p2p-provisioner"
	}
	if err = call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/uma-policy/"+url.PathEscape(res.ID), pat, map[string]any{"name": provisioner + " access to " + g.ID, "clients": []string{provisioner}, "scopes": []string{"GatewayConfig.Publish", "Namespace.Manage"}}, nil); err != nil {
		return err
	}
	if err = k.AddGroup(ctx, pat, root.ID, g.ID); err != nil {
		return err
	}
	group, err = k.Group(ctx, pat, g.ID)
	if err != nil {
		return err
	}
	group.Attributes = map[string][]string{"org": {g.Org}, "org-enabled": {"false"}, "perm-data-plane": {"sdx-edge"}, "perm-domains": g.Domains}
	if g.Runtime != "" {
		group.Attributes["perm-runtime-group"] = []string{g.Runtime}
	}
	if g.ClientID != "" {
		group.Attributes["perm-route-paths"] = []string{"/sdx/0/" + g.ClientID}
	}
	if err = call(ctx, "PUT", k.admin()+"/groups/"+url.PathEscape(group.ID), pat, group, nil); err != nil {
		return err
	}
	if g.Runtime == "" {
		return k.Grant(ctx, pat, res.ID, sub, "Namespace.View")
	}
	parent, name := "/runtimes", g.Runtime
	roles := map[string][]string{"subsystem-owner": {"Namespace.View", "Subsystem.Manage"}, "tech-lead": {"Namespace.View", "Subsystem.Manage", "GatewayPattern.Publish"}}
	if g.ClientID != "" {
		parent, name = "/systems", g.ClientID
		roles["access-manager"] = []string{"Namespace.View", "Connection.Manage"}
	}
	return k.provisionRoles(ctx, pat, base, g.ID, res.ID, parent, name, roles, sub)
}

func Pattern(ctx context.Context, pattern, action string, params map[string]any) (map[string]any, error) {
	var out map[string]any
	err := call(ctx, "POST", strings.TrimRight(os.Getenv("PROVISIONER_URL"), "/")+"/patterns/"+url.PathEscape(pattern)+"?action="+url.QueryEscape(action), "", map[string]any{"parameters": params}, &out)
	return out, err
}

// RemoveEdge only handles unconfigured subsystem gateways. The caller holds
// the subsystem row lock and has checked for active connections.
func (k Keycloak) RemoveEdge(ctx context.Context, pat, org, ns string) (bool, error) {
	group, err := k.Group(ctx, pat, ns)
	if err == Status(404) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !strings.HasPrefix(ns, "sdx-") || group.Value("org") != org || group.Value("perm-data-plane") != "sdx-edge" || group.Value("perm-route-paths") == "" || group.ID == "" {
		return false, ErrDependencies
	}
	var resources []json.RawMessage
	if err = call(ctx, "GET", strings.TrimRight(os.Getenv("PROVISIONER_URL"), "/")+"/gateways/"+url.PathEscape(ns)+"/resources", "", nil, &resources); err != nil {
		return false, err
	}
	if resources == nil || len(resources) != 0 {
		return false, ErrDependencies
	}
	services, err := k.Services(ctx, ns)
	if err != nil {
		return false, err
	}
	if len(services) != 0 {
		return false, ErrDependencies
	}
	var ids []string
	if err = call(ctx, "GET", k.authorizationIssuer()+"/authz/protection/resource_set?exactName=true&name="+url.QueryEscape(ns), pat, nil, &ids); err != nil {
		return false, err
	}
	for _, id := range ids {
		r, err := k.Resource(ctx, pat, id)
		if err != nil {
			return false, err
		}
		if r.Name == ns && r.Type == "namespace" {
			if err = k.Delete(ctx, pat, id); err != nil {
				return false, err
			}
		}
	}
	return true, call(ctx, "DELETE", k.admin()+"/groups/"+url.PathEscape(group.ID), pat, nil, nil)
}
