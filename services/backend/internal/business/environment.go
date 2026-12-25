package business

import (
	"context"
	"errors"
	"slices"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (g Gateways) Configure(ctx context.Context, ns, id string, e data.Environment) (string, error) {
	if (e.CredentialIssuer.Connect != nil) != (e.Flow == "client-credentials") || !slices.Contains([]string{"client-credentials", "public", "protected-externally", "kong-api-key-acl", "kong-api-key-only", "kong-acl-only"}, e.Flow) {
		return "", Unsupported
	}
	var org, unit string
	if e.Active {
		pat, err := g.KC.Login(ctx)
		if err != nil {
			return "", err
		}
		group, err := g.KC.Group(ctx, pat, ns)
		if err != nil {
			return "", err
		}
		if group.Value("org-enabled") != "true" || e.Flow == "kong-acl-only" {
			return "", errors.New("gateway is not enabled for publishing")
		}
		org = group.Value("org")
		unit = group.Value("org-unit")
		if org == "" || unit == "" {
			return "", Forbidden
		}
		var issuers []string
		if e.Flow == "client-credentials" {
			issuer, err := g.Store.EnvironmentIssuer(ctx, ns, id, e.CredentialIssuer.Connect.ID)
			if err != nil || issuer == "" {
				return "", Forbidden
			}
			issuers = append(issuers, issuer)
		}
		for _, service := range e.Services.Connect {
			key, err := g.Store.ServiceKey(ctx, ns, service.ID)
			if err != nil {
				return "", err
			}
			plugins, err := g.KC.PluginNames(ctx, key, issuers...)
			if err != nil {
				return "", err
			}
			if e.Flow == "client-credentials" && !slices.Contains(plugins, "jwt-keycloak") || (e.Flow == "kong-api-key-acl" || e.Flow == "kong-api-key-only") && !slices.Contains(plugins, "key-auth") || e.Flow == "kong-api-key-acl" && !slices.Contains(plugins, "acl") {
				return "", errors.New("required Kong plugins are missing")
			}
		}
	}
	return g.Store.UpdateEnvironment(ctx, ns, id, org, unit, e)
}

func (g Gateways) PublishBound(ctx context.Context, ns string, p data.PublicProduct) (string, bool, error) {
	if p.AppID == "" {
		p.AppID, _ = Identifier("v3", "product")
	}
	if p.Dataset == "" || len(p.Environments) == 0 {
		return "", false, Unsupported
	}
	services, err := g.KC.Services(ctx, ns)
	if err != nil {
		return "", false, err
	}
	keys := map[string]string{}
	for _, s := range services {
		keys[s.Name] = s.ID
	}
	used := map[string]bool{}
	for i, e := range p.Environments {
		if e.AppID == "" {
			p.Environments[i].AppID, _ = Identifier("v3", "environment")
		}
		if e.Name == "" || len(e.Services) == 0 || (e.CredentialIssuer != "") != (e.Flow == "client-credentials") || !slices.Contains([]string{"kong-api-key-acl", "kong-api-key-only", "public", "protected-externally", "client-credentials"}, e.Flow) {
			return "", false, Unsupported
		}
		for _, name := range e.Services {
			key := keys[name]
			if key == "" || used[key] {
				return "", false, InvalidGateway
			}
			used[key] = true
		}
	}
	if _, err = g.Store.ServiceList(ctx, ns, services); err != nil {
		return "", false, err
	}
	return g.Store.PublishBound(ctx, ns, p, keys)
}
