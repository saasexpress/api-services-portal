package business

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"slices"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (g Gateways) Targets(ctx context.Context, ns, env string) ([]data.Target, error) {
	services, err := g.Store.Targets(ctx, ns, env)
	if err != nil {
		return nil, err
	}
	for j, t := range services {
		services[j].Routes, err = g.KC.Routes(ctx, t.External)
		if err != nil {
			return nil, err
		}
	}
	return services, nil
}

type controls struct {
	consumer, flow   string
	services, routes map[string]data.Target
	current          map[string]data.Control
}

func (g Gateways) controls(ctx context.Context, ns, id, env string, byAccess bool) (controls, error) {
	c := controls{services: map[string]data.Target{}, routes: map[string]data.Target{}, current: map[string]data.Control{}}
	var err error
	c.consumer, c.flow, err = g.Store.ControlConsumer(ctx, ns, id, env, byAccess)
	if err != nil || c.consumer == "" {
		return c, Forbidden
	}
	targets, err := g.Targets(ctx, ns, env)
	if err != nil {
		return c, err
	}
	for _, svc := range targets {
		for _, route := range svc.Routes {
			c.routes[route.ID] = route
		}
		svc.Routes = nil
		c.services[svc.ID] = svc
	}
	plugins, err := g.KC.Controls(ctx, c.consumer)
	if err != nil {
		return c, err
	}
	for _, p := range plugins {
		if p.ID == "" || !slices.Contains(p.Tags, "ns."+ns) || p.Consumer == nil || p.Consumer.ID != c.consumer || p.Name != "ip-restriction" && p.Name != "rate-limiting" {
			continue
		}
		if p.Service != nil && p.Route == nil {
			for _, t := range c.services {
				if p.Service.ID == t.External {
					c.current[p.ID] = p
				}
			}
		} else if p.Route != nil && p.Service == nil && c.routes[p.Route.ID].ID != "" {
			c.current[p.ID] = p
		}
	}
	return c, nil
}
func (g Gateways) ClientDetails(ctx context.Context, ns, id, env string, byAccess bool) (any, error) {
	raw, err := g.Store.ClientDetails(ctx, ns, id, env, byAccess)
	if err != nil {
		return nil, err
	}
	var result map[string]map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	c, err := g.controls(ctx, ns, id, env, byAccess)
	if err != nil {
		return nil, err
	}
	plugins := []map[string]any{}
	for _, p := range c.current {
		cfg := map[string]any{}
		for _, k := range []string{"policy", "allow", "second", "minute", "hour", "day"} {
			if v, ok := p.Config[k]; ok {
				cfg[k] = v
			}
		}
		b, _ := json.Marshal(cfg)
		row := map[string]any{"id": p.ID, "name": p.Name, "config": string(b), "route": nil, "service": nil}
		if p.Service != nil {
			for _, svc := range c.services {
				if svc.External == p.Service.ID {
					row["service"] = svc
				}
			}
		} else {
			row["route"] = c.routes[p.Route.ID]
		}
		plugins = append(plugins, row)
	}
	result["getConsumerProdEnvAccess"]["plugins"] = plugins
	return result, nil
}
func controlConfig(p data.Control) (map[string]any, error) {
	cfg := map[string]any{}
	switch p.Name {
	case "ip-restriction":
		list, ok := p.Config["allow"].([]any)
		if !ok || len(list) == 0 {
			return nil, Forbidden
		}
		for _, v := range list {
			s, _ := v.(string)
			if _, err := netip.ParseAddr(s); err != nil {
				if _, err = netip.ParsePrefix(s); err != nil {
					return nil, Forbidden
				}
			}
		}
		cfg["allow"] = list
	case "rate-limiting":
		for _, key := range []string{"second", "minute", "hour", "day"} {
			if v := p.Config[key]; v != nil {
				n, ok := v.(float64)
				if !ok || n < 1 || n > 2147483647 || float64(int(n)) != n {
					return nil, Forbidden
				}
				cfg[key] = n
			}
		}
		if len(cfg) == 0 {
			return nil, Forbidden
		}
		cfg["policy"] = p.Config["policy"]
		if cfg["policy"] == "redis" {
			if os.Getenv("KONG_LIMIT_REDIS_HOST") == "" {
				return nil, Unsupported
			}
			cfg["redis_host"] = os.Getenv("KONG_LIMIT_REDIS_HOST")
			cfg["redis_password"] = os.Getenv("KONG_LIMIT_REDIS_PASSWORD")
		} else if cfg["policy"] != "local" {
			return nil, Forbidden
		}
	default:
		return nil, Unsupported
	}
	return cfg, nil
}
func (g Gateways) UpdateControls(ctx context.Context, ns, id, env, raw string) error {
	var input struct {
		Plugins                    []data.Control
		DefaultClientScopes, Roles []string
	}
	if json.Unmarshal([]byte(raw), &input) != nil || input.Plugins == nil {
		return Unsupported
	}
	c, err := g.controls(ctx, ns, id, env, false)
	if err != nil {
		return err
	}
	if c.flow != "client-credentials" && len(input.DefaultClientScopes)+len(input.Roles) > 0 {
		return Forbidden
	}
	keep, err := c.prepare(ns, input.Plugins)
	if err != nil {
		return err
	}
	var rollback []func() error
	revert := func(err error) error {
		for j := len(rollback) - 1; j >= 0; j-- {
			err = errors.Join(err, rollback[j]())
		}
		return err
	}
	restore := func(p data.Control) func() error {
		return func() error { _, err := g.KC.WriteControl(context.WithoutCancel(ctx), p); return err }
	}
	for _, p := range input.Plugins {
		key, err := g.KC.WriteControl(ctx, p)
		if err != nil {
			return revert(err)
		}
		if p.ID == "" {
			rollback = append(rollback, func() error { return g.KC.DeleteControl(context.WithoutCancel(ctx), key) })
		} else {
			rollback = append(rollback, restore(c.current[p.ID]))
		}
	}
	for key, p := range c.current {
		if !keep[key] {
			if err = g.KC.DeleteControl(ctx, key); err != nil {
				return revert(err)
			}
			rollback = append(rollback, restore(p))
		}
	}
	if c.flow == "client-credentials" && input.DefaultClientScopes != nil {
		body, _ := json.Marshal(map[string]any{"defaultClientScopes": input.DefaultClientScopes, "roles": input.Roles})
		if err = g.EditClient(ctx, ns, id, env, string(body)); err != nil {
			return revert(err)
		}
	}
	return nil
}

func (c controls) prepare(ns string, plugins []data.Control) (map[string]bool, error) {
	keep := map[string]bool{}
	for j, p := range plugins {
		cfg, err := controlConfig(p)
		if err != nil {
			return nil, err
		}
		if p.ID != "" && (keep[p.ID] || c.current[p.ID].Name != p.Name) {
			return nil, Forbidden
		}
		keep[p.ID] = true
		q := data.Control{ID: p.ID, Config: cfg, Name: p.Name, Consumer: &data.Ref{ID: c.consumer}, Tags: []string{"ns." + ns}}
		if p.Service != nil && p.Route == nil && c.services[p.Service.ID].External != "" {
			q.Service = &data.Target{ID: c.services[p.Service.ID].External}
		} else if p.Route != nil && p.Service == nil && c.routes[p.Route.ID].External != "" {
			q.Route = &data.Target{ID: c.routes[p.Route.ID].External}
		} else {
			return nil, Forbidden
		}
		plugins[j] = q
	}

	return keep, nil
}

// Without an ACL, a newly minted key needs a separate deny rule until review.
func pendingBlock(ns, consumer string) data.Control {
	return data.Control{Name: "request-termination", Consumer: &data.Ref{ID: consumer}, Tags: []string{"ns." + ns, "portal-pending"}, Config: map[string]any{"status_code": 403, "message": "Pending approval"}}
}

func (g Gateways) approveKeyOnly(ctx context.Context, ns, env, consumer, raw string) (func() error, error) {
	var input struct {
		Plugins                    []data.Control
		Roles, DefaultClientScopes []string
	}
	if json.Unmarshal([]byte(raw), &input) != nil || len(input.Roles)+len(input.DefaultClientScopes) > 0 {
		return nil, Unsupported
	}
	existing, err := g.KC.Controls(ctx, consumer)
	if err != nil {
		return nil, err
	}
	block := ""
	for _, p := range existing {
		if p.Name == "request-termination" && p.Consumer != nil && p.Consumer.ID == consumer && slices.Contains(p.Tags, "portal-pending") && slices.Contains(p.Tags, "ns."+ns) {
			block = p.ID
		}
	}
	if block == "" {
		return nil, Forbidden
	}
	targets, err := g.Targets(ctx, ns, env)
	if err != nil {
		return nil, err
	}
	c := controls{consumer: consumer, services: map[string]data.Target{}, routes: map[string]data.Target{}}
	for _, svc := range targets {
		c.services[svc.ID] = svc
		for _, route := range svc.Routes {
			c.routes[route.ID] = route
		}
	}
	if _, err = c.prepare(ns, input.Plugins); err != nil {
		return nil, err
	}
	var added []string
	released := false
	undo := func() error {
		var result error
		safe := context.WithoutCancel(ctx)
		if released {
			_, result = g.KC.WriteControl(safe, pendingBlock(ns, consumer))
		}
		for _, id := range added {
			result = errors.Join(result, g.KC.DeleteControl(safe, id))
		}
		return result
	}
	for _, p := range input.Plugins {
		id, err := g.KC.WriteControl(ctx, p)
		if err != nil {
			return undo, err
		}
		added = append(added, id)
	}
	if err = g.KC.DeleteControl(ctx, block); err != nil {
		return undo, err
	}
	released = true
	return undo, nil
}

// ChangePlugin alters one owned control without replacing unrelated plugins.
func (g Gateways) ChangePlugin(ctx context.Context, ns, consumer, pluginID string, plugin *data.Control) error {
	envs, err := g.Store.ConsumerEnvironments(ctx, ns, consumer)
	if err != nil {
		return err
	}
	for _, env := range envs {
		c, err := g.controls(ctx, ns, consumer, env, false)
		if err != nil {
			return err
		}
		if pluginID != "" && c.current[pluginID].ID == "" {
			continue
		}
		if plugin == nil {
			if pluginID == "" {
				return Forbidden
			}
			return g.KC.DeleteControl(ctx, pluginID)
		}
		update := *plugin
		update.ID = pluginID
		if update.Service != nil {
			for _, target := range c.services {
				if target.External == update.Service.ID {
					update.Service = &data.Target{ID: target.ID}
				}
			}
		}
		items := []data.Control{update}
		if _, err = c.prepare(ns, items); err != nil {
			continue
		}
		_, err = g.KC.WriteControl(ctx, items[0])
		return err
	}
	return Forbidden
}
