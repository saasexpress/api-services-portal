package feeder

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/saasexpress/api-services-portal/services/feeder/internal/mask"
)

func obj(v any) record { x, _ := v.(record); return x }
func list(v any) []any { x, _ := v.([]any); return x }
func str(v any) string { x, _ := v.(string); return x }
func (s *Server) fetchKong(ctx context.Context, base, scope, key string) (map[string][]record, error) {
	data := map[string][]record{}
	for _, kind := range []string{"services", "routes", "consumers", "plugins", "acls"} {
		path := "/" + kind
		switch scope {
		case "namespace":
			path += "?tags=" + url.QueryEscape("ns."+key)
		case "consumer":
			if kind == "services" || kind == "routes" {
				continue
			}
			prefix := "/consumers/" + url.PathEscape(key)
			if kind == "consumers" {
				var c record
				if err := s.request(ctx, "GET", base+prefix, nil, &c); err != nil {
					// A consumer may exist on only one of several control planes.
					if errors.Is(err, errMissing) {
						return data, nil
					}
					return nil, err
				}
				data[kind] = []record{c}
				continue
			}
			path = prefix + path
		}
		seen := map[string]bool{}
		for path != "" {
			if !strings.HasPrefix(path, "/") || seen[path] {
				return nil, errors.New("invalid Kong pagination")
			}
			seen[path] = true
			var page struct {
				Data []record
				Next string
			}
			if err := s.request(ctx, "GET", base+path, nil, &page); err != nil {
				return nil, err
			}
			if page.Data == nil {
				return nil, fmt.Errorf("missing Kong %s data", kind)
			}
			data[kind] = append(data[kind], page.Data...)
			path = page.Next
		}
	}
	return data, nil
}

func (s *Server) syncKong(ctx context.Context, scope, key string) error {
	ids := map[string]map[string]bool{"GatewayService": {}, "GatewayRoute": {}}
	var failures []error
	count := 0
	for _, base := range strings.Split(s.kong, ",") {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			continue
		}
		count++
		data, err := s.fetchKong(ctx, base, scope, key)
		if err == nil {
			err = s.publishKong(ctx, data, ids, scope)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	if count == 0 {
		return errors.New("no Kong endpoints")
	}
	// Never prune against a partial view of the control planes.
	if len(failures) > 0 || scope != "namespace" {
		return errors.Join(failures...)
	}
	for _, name := range []string{"GatewayRoute", "GatewayService"} {
		path := "/feed/" + name + "/"
		var rows []struct{ ExtForeignKey string }
		if err := s.request(ctx, "GET", s.dst+path+"namespace/"+url.PathEscape(key), nil, &rows); err != nil {
			return err
		}
		for _, r := range rows {
			if r.ExtForeignKey != "" && !ids[name][r.ExtForeignKey] {
				if err := s.send(ctx, "DELETE", path+url.PathEscape(r.ExtForeignKey), nil, ""); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Server) publishKong(
	ctx context.Context,
	data map[string][]record,
	ids map[string]map[string]bool,
	scope string,
) error {
	byOwner := map[string]map[string][]record{"service": {}, "route": {}, "consumer": {}}
	for _, p := range data["plugins"] {
		mask.Plugin(p)
		for kind, index := range byOwner {
			if kind != "consumer" && p["consumer"] != nil {
				continue
			}
			if id := str(obj(p[kind])["id"]); id != "" {
				index[id] = append(index[id], p)
			}
		}
	}
	groups := map[string][]any{}
	for _, acl := range data["acls"] {
		id := str(obj(acl["consumer"])["id"])
		groups[id] = append(groups[id], acl["group"])
	}
	for _, kind := range []string{"service", "route", "consumer"} {
		name := "Gateway" + strings.ToUpper(kind[:1]) + kind[1:]
		for _, r := range data[kind+"s"] {
			id := str(r["id"])
			if id == "" {
				return errors.New("missing Kong entity id")
			}
			if kind != "consumer" {
				ids[name][id] = true
			}
			hash("kong", r)
			plugins := []record{}
			for _, p := range byOwner[kind][id] {
				child := maps.Clone(p)
				hash("kong", child)
				if child["tags"] == nil {
					child["tags"] = []string{}
				}
				if kind != "consumer" {
					child["service"] = nil
					child["route"] = nil
				}
				plugins = append(plugins, child)
			}
			r["plugins"] = plugins
			if kind == "consumer" {
				r["aclGroups"] = append([]any{}, groups[id]...)
			}
			if err := s.send(ctx, "PUT", "/feed/"+name, r, "kong"); err != nil {
				return err
			}
		}
	}
	if scope == "consumer" {
		return nil
	}
	for _, p := range data["plugins"] {
		if p["name"] != "acl" || p["enabled"] != true {
			continue
		}
		ns := "unknown"
		for _, tag := range list(p["tags"]) {
			if t := str(tag); strings.HasPrefix(t, "ns.") && strings.Count(t, ".") == 1 {
				ns = t[3:]
				break
			}
		}
		for _, a := range list(obj(p["config"])["allow"]) {
			group := record{"namespace": ns, "name": a}
			hash("kong", group)
			group["id"] = ns + "." + str(a)
			if err := s.send(ctx, "PUT", "/feed/GatewayGroup", group, "kong"); err != nil {
				return err
			}
		}
	}
	return nil
}
