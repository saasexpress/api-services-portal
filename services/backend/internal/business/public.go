package business

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func clean(m map[string]any) {
	for k, v := range m {
		if v == nil || v == "" {
			delete(m, k)
		} else if child, ok := v.(map[string]any); ok {
			clean(child)
		}
	}
}

func Catalog(entries []data.Entry, v1, detail bool) ([]map[string]any, error) {
	result := []map[string]any{}
	byName := map[string]map[string]any{}
	for _, entry := range entries {
		d, p := entry.Dataset, entry.Product
		name := d["name"].(string)
		if found := byName[name]; found != nil {
			d = found
		} else {
			byName[name] = d
			result = append(result, d)
			if detail {
				delete(d, "id")
			} else {
				delete(d, "isInCatalog")
			}
			if v1 {
				for _, key := range []string{"organization", "organizationUnit"} {
					if org, ok := d[key].(map[string]any); ok {
						delete(org, "name")
					}
				}
			} else {
				delete(d, "sector")
				clean(d)
				if raw, ok := d["tags"].(string); ok {
					var tags any
					if err := json.Unmarshal([]byte(raw), &tags); err != nil {
						return nil, err
					}
					d["tags"] = tags
				}
			}
			d["products"] = []map[string]any{}
		}
		if v1 {
			p["dataset"] = nil
		}
		for _, env := range p["environments"].([]any) {
			m := env.(map[string]any)
			delete(m, "serviceKeys")
			if m["services"] == nil {
				delete(m, "services")
			}
			for _, key := range []string{"anonymous", "twoTieredHidden"} {
				if m[key] != true {
					delete(m, key)
				}
			}
		}
		d["products"] = append(d["products"].([]map[string]any), p)
	}
	return result, nil
}

type RouteSuggestion struct {
	ServiceName string   `json:"serviceName"`
	Names       []string `json:"names"`
	Hosts       []string `json:"hosts"`
}
type RouteAvailability struct {
	Available  bool            `json:"available"`
	Suggestion RouteSuggestion `json:"suggestion"`
}

func Availability(service, gateway string, taken map[string]bool) RouteAvailability {
	for n := 1; ; n++ {
		name := service
		if n == 2 {
			name = gateway + "-" + service
		} else if n > 2 {
			name = fmt.Sprintf("%s-%d-%s", gateway, n, service)
		}
		names := []string{name, name + "-dev", name + "-test"}
		hosts := []string{name + ".api.gov.bc.ca", name + ".dev.api.gov.bc.ca", name + ".test.api.gov.bc.ca", name + "-api-gov-bc-ca.dev.api.gov.bc.ca", name + "-api-gov-bc-ca.test.api.gov.bc.ca"}
		found := false
		for _, k := range append(names, hosts...) {
			if taken[k] {
				found = true
				break
			}
		}
		if !found {
			return RouteAvailability{n == 1, RouteSuggestion{name, names, hosts}}
		}
	}
}

func (g Gateways) Catalog(ctx context.Context, entries []data.Entry, v1, detail bool) ([]map[string]any, error) {
	if detail && g.KC.Kong != "" {
		for _, entry := range entries {
			envs, _ := entry.Product["environments"].([]any)
			for _, item := range envs {
				env, _ := item.(map[string]any)
				keys, _ := env["serviceKeys"].([]any)
				if len(keys) == 0 {
					continue
				}
				var anonymous, hidden bool
				for _, key := range keys {
					id, ok := key.(string)
					if !ok || id == "" {
						return nil, data.ErrFlow
					}
					a, h, err := g.KC.AccessFlags(ctx, id)
					if err == data.Status(404) {
						continue
					}
					if err != nil {
						return nil, err
					}
					anonymous = anonymous || a
					hidden = hidden || h
				}
				env["anonymous"] = anonymous
				env["twoTieredHidden"] = hidden && !v1
			}
		}
	}
	return Catalog(entries, v1, detail)
}
