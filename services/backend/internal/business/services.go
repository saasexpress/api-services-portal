package business

import (
	"context"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (g Gateways) ServiceViews(ctx context.Context, ns, id string) ([]map[string]any, error) {
	services, err := g.KC.Services(ctx, ns)
	if err != nil {
		return nil, err
	}
	if _, err = g.Store.ServiceList(ctx, ns, services); err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, s := range services {
		allowed[s.ID] = true
	}
	rows, err := g.Store.ServiceViews(ctx, ns, id)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, row := range rows {
		key, _ := row["key"].(string)
		if !allowed[key] {
			continue
		}
		delete(row, "key")
		parts, err := g.KC.ServiceComponents(ctx, key, id != "")
		if err != nil {
			return nil, err
		}
		row["plugins"], row["routes"] = parts["plugins"], parts["routes"]
		if id == "" {
			delete(row, "namespace")
			delete(row, "host")
			delete(row, "tags")
		} else if e, ok := row["environment"].(map[string]any); ok {
			if p, ok := e["product"].(map[string]any); ok {
				delete(p, "id")
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (g Gateways) ServicePlugins(ctx context.Context, ns string) ([]map[string]string, error) {
	services, err := g.KC.Services(ctx, ns)
	if err != nil {
		return nil, err
	}
	out := []map[string]string{}
	for _, svc := range services {
		plugins, err := g.KC.ComponentPlugins(ctx, "services", svc.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range plugins {
			out = append(out, map[string]string{"id": p.ID, "name": p.Name})
		}
	}
	return out, nil
}

func (g Gateways) GatewayRoutes(ctx context.Context, token, ns string) ([]data.RouteSummary, error) {
	if err := g.Manage(ctx, token, ns); err != nil {
		return nil, err
	}
	services, err := g.KC.Services(ctx, ns)
	if err != nil {
		return nil, err
	}
	result := []data.RouteSummary{}
	for _, svc := range services {
		routes, err := g.KC.RouteSummaries(ctx, svc)
		if err != nil {
			return nil, err
		}
		result = append(result, routes...)
	}
	return result, nil
}
