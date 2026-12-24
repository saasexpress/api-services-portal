package business

import (
	"context"
	"slices"
	"strings"
)

type Report map[string][]map[string]any

func (g Gateways) Report(ctx context.Context, token string, ids []string) (Report, error) {
	if token == "" {
		return nil, Forbidden
	}
	available, err := g.List(ctx, token)
	if err != nil {
		return nil, err
	}
	pat, err := g.KC.Login(ctx)
	if err != nil {
		return nil, err
	}
	out := Report{}
	for _, gw := range available {
		id, ns := stringValue(gw["id"]), stringValue(gw["name"])
		if len(ids) > 0 && !slices.Contains(ids, id) {
			continue
		}
		if err = g.View(ctx, token, ns); err == Forbidden {
			continue
		} else if err != nil {
			return nil, err
		}
		group, err := g.KC.Group(ctx, pat, ns)
		if err != nil {
			return nil, err
		}
		gw["org"], gw["orgUnit"] = group.Value("org"), group.Value("org-unit")
		gw["permDomains"], gw["permProtectedNs"], gw["permDataPlane"] = strings.Join(group.Attributes["perm-domains"], ", "), group.Value("perm-protected-ns"), group.Value("perm-data-plane")
		out["namespaces"] = append(out["namespaces"], gw)
		add := func(tab string, row map[string]any) {
			row["displayName"] = gw["displayName"]
			out[tab] = append(out[tab], row)
		}
		tickets, err := g.KC.Tickets(ctx, pat, id)
		if err != nil {
			return nil, err
		}
		if err = g.KC.Enrich(ctx, pat, tickets); err != nil {
			return nil, err
		}
		for _, t := range tickets {
			if t.Granted && t.Resource == id {
				add("ns_access", map[string]any{"namespace": ns, "subject": t.Requester, "subjectName": t.RequesterName, "scope": t.ScopeName})
			}
		}
		requests, err := g.Store.ConsumerReport(ctx, ns, true)
		if err != nil {
			return nil, err
		}
		for _, row := range requests {
			add("consumer_requests", row)
		}
		consumers, err := g.Store.ConsumerReport(ctx, ns, false)
		if err != nil {
			return nil, err
		}
		for _, row := range consumers {
			add("consumer_access", row)
		}
		services, err := g.Store.ServiceReportRows(ctx, ns)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, row := range services {
			name := stringValue(row["service_name"])
			if !seen[name] {
				seen[name] = true
				add("gateway_metrics", row)
				for _, c := range consumers {
					if c["prod_name"] != nil && c["prod_name"] == row["prod_name"] && c["prod_env_name"] == row["prod_env_name"] {
						add("service_access", map[string]any{"namespace": ns, "service_name": name, "consumer_username": c["consumer_username"], "perm_acl": c["perm_acl"], "perm_scope": c["perm_scope"], "perm_role": c["perm_role"]})
					}
				}
			}
			if row["plugin_name"] != nil {
				if row["consumer_username"] == nil {
					add("gateway_controls", row)
				} else {
					add("consumer_controls", row)
				}
			}
		}
	}
	return out, nil
}
