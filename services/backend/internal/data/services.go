package data

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"net/url"
	"slices"
)

func (s *Store) ServiceViews(ctx context.Context, ns, id string) ([]map[string]any, error) {
	rows, err := s.Query(ctx, `select json_build_object('id',s.id::text,'name',s.name,'updatedAt',to_char(s."updatedAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
 'namespace',s.namespace,'host',s.host,'tags',s.tags,'key',s."extForeignKey",
 'environment',case when p.id is not null then json_build_object('id',e.id::text,'name',e.name,'active',e.active,'flow',e.flow,
 'product',json_build_object('id',p.id::text,'name',p.name,'organization',case when o.id is not null then json_build_object('title',o.title) end,'organizationUnit',case when u.id is not null then json_build_object('title',u.title) end)) end)
 from "GatewayService" s left join "Environment" e on e.id=s.environment left join "Product" p on p.id=e.product and p.namespace=s.namespace
 left join "Organization" o on o.id=p.organization left join "OrganizationUnit" u on u.id=p."organizationUnit"
 where s.namespace=$1 and s."extSource"='kong' and ($2='' or s.id::text=$2) order by s.name limit 200`, ns, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}

func (s *Store) Metrics(ctx context.Context, ns, query, name string, days []string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(jsonb_build_object('query',m.query,'day',m.day,'metric',m.metric,'values',m.values) ||
 case when $3<>'' then jsonb_build_object('service',json_build_object('name',s.name)) else '{}'::jsonb end order by m.day),'[]')
 from "Metric" m left join "GatewayService" s on s.id=m.service and s.namespace=$1 where m.namespace=$1 and m.query=$2 and ($3='' or strpos(s.name,$3)>0) and ($4::text[] is null or m.day=any($4))`, ns, query, name, days).Scan(&result)
	return result, err
}

func (k Keycloak) ServiceComponents(ctx context.Context, key string, detail bool) (map[string]any, error) {
	out := map[string]any{}
	for _, part := range []string{"routes", "plugins"} {
		var page struct {
			Data []struct {
				ID, Name              string
				Hosts, Methods, Paths []string
			}
			Next *string
		}
		err := call(ctx, "GET", k.Kong+"/services/"+url.PathEscape(key)+"/"+part+"?size=1000", "", nil, &page)
		if err != nil {
			return nil, err
		}
		if page.Next != nil {
			return nil, ErrFlow
		}
		items := []map[string]string{}
		for _, d := range page.Data {
			item := map[string]string{"id": d.ID, "name": d.Name}
			if detail && part == "routes" {
				for name, values := range map[string][]string{"hosts": d.Hosts, "methods": d.Methods, "paths": d.Paths} {
					raw, _ := json.Marshal(values)
					item[name] = string(raw)
				}
			}
			items = append(items, item)
		}
		out[part] = items
	}
	return out, nil
}

type RouteSummary struct {
	Name    string          `json:"name,omitempty"`
	Tags    []string        `json:"tags,omitempty"`
	Hosts   []string        `json:"hosts,omitempty"`
	Paths   []string        `json:"paths,omitempty"`
	Methods []string        `json:"methods,omitempty"`
	Service string          `json:"service,omitempty"`
	Plugins []PluginSummary `json:"plugins,omitempty"`
}

type PluginSummary struct {
	ID   string   `json:"-"`
	Name string   `json:"name"`
	Tags []string `json:"tags,omitempty"`
}

// Only expose plugin metadata. The raw configuration can contain credentials.
func (k Keycloak) ComponentPlugins(ctx context.Context, kind, id string) ([]PluginSummary, error) {
	if (kind != "services" && kind != "routes") || id == "" {
		return nil, ErrFlow
	}
	var page struct {
		Data []struct {
			ID, Name string
			Tags     []string
			Consumer *Ref
		}
		Next *string
	}
	if err := call(ctx, "GET", k.Kong+"/"+kind+"/"+url.PathEscape(id)+"/plugins?size=1000", "", nil, &page); err != nil {
		return nil, err
	}
	if page.Next != nil {
		return nil, ErrFlow
	}
	plugins := []PluginSummary{}
	for _, p := range page.Data {
		if p.Consumer == nil {
			plugins = append(plugins, PluginSummary{ID: p.ID, Name: p.Name, Tags: p.Tags})
		}
	}
	return plugins, nil
}

func (k Keycloak) RouteSummaries(ctx context.Context, svc Service) ([]RouteSummary, error) {
	var page struct {
		Data []struct {
			ID, Name                    string
			Tags, Hosts, Paths, Methods []string
			Service                     Ref
		}
		Next *string
	}
	if err := call(ctx, "GET", k.Kong+"/services/"+url.PathEscape(svc.ID)+"/routes?size=1000", "", nil, &page); err != nil {
		return nil, err
	}
	if page.Next != nil {
		return nil, ErrFlow
	}
	out := []RouteSummary{}
	for _, r := range page.Data {
		if r.Service.ID != svc.ID {
			return nil, ErrFlow
		}
		plugins, err := k.ComponentPlugins(ctx, "routes", r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, RouteSummary{Name: r.Name, Tags: r.Tags, Hosts: r.Hosts, Methods: r.Methods, Paths: r.Paths, Service: svc.ID, Plugins: plugins})
	}
	return out, nil
}

// AccessFlags reads only the two public directory flags from the live gateway.
// No consumer identifiers or plugin configuration leave the data layer.
func (k Keycloak) AccessFlags(ctx context.Context, svc string) (bool, bool, error) {
	var page struct {
		Data []struct {
			Name     string
			Enabled  bool
			Tags     []string
			Consumer *Ref
			Config   struct{ Anonymous string }
		}
		Next *string
	}
	if err := call(ctx, "GET", k.Kong+"/services/"+url.PathEscape(svc)+"/plugins?size=1000", "", nil, &page); err != nil {
		return false, false, err
	}
	if page.Next != nil {
		return false, false, ErrFlow
	}
	var anonymous, hidden bool
	for _, p := range page.Data {
		if !p.Enabled || p.Consumer != nil {
			continue
		}
		if slices.Contains(p.Tags, "aps.two-tiered-hidden") {
			hidden = true
		}
		if (p.Name == "key-auth" || p.Name == "jwt-keycloak") && p.Config.Anonymous != "" && p.Config.Anonymous != "false" && p.Config.Anonymous != "0" {
			anonymous = true
		}
	}
	return anonymous, hidden, nil
}

// Route availability includes configuration that has not reached the metrics
// feed yet. Keep only names and hosts from each page.
func (k Keycloak) LiveRouteNames(ctx context.Context, taken map[string]bool) error {
	for _, kind := range []string{"routes", "services"} {
		offset := ""
		seen := map[string]bool{}
		for {
			var page struct {
				Data []struct {
					Name  string
					Hosts []string
				}
				Offset string
				Next   *string
			}
			endpoint := k.Kong + "/" + kind + "?size=1000"
			if offset != "" {
				endpoint += "&offset=" + url.QueryEscape(offset)
			}
			if err := call(ctx, "GET", endpoint, "", nil, &page); err != nil {
				return err
			}
			for _, item := range page.Data {
				if item.Name != "" {
					taken[item.Name] = true
				}
				for _, host := range item.Hosts {
					taken[host] = true
				}
			}
			if page.Next == nil {
				break
			}
			if page.Offset == "" || seen[page.Offset] {
				return ErrFlow
			}
			offset = page.Offset
			seen[offset] = true
		}
	}
	return nil
}
