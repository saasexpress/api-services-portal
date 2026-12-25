package controllers

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

func (s *Server) gateway(r *http.Request) (any, error) {
	id := r.PathValue("gateway")
	q := r.URL.Query()
	envs := slices.Sorted(maps.Keys(s.Gateway))
	path := "namespaces/" + esc(id) + "/resources"
	if r.Method == "DELETE" {
		if len(envs) == 0 {
			return nil, problem{500, "No environments configured"}
		}
	} else {
		if env := q.Get("environment"); env != "" {
			envs = []string{env}
		}
		if tag := q.Get("tag"); tag != "" {
			path += "?tag=" + url.QueryEscape(tag)
		}
	}
	resources := []M{}
	for _, env := range envs {
		var rows []M
		if err := s.Gateway[env].Do(r.Context(), "GET", path, nil, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, problem{502, "Invalid gateway response"}
		}
		resources = append(resources, rows...)
	}
	if r.Method != "DELETE" {
		return resources, nil
	}
	if len(resources) > 0 {
		return nil, problem{409, "Remove configured resources before deleting the gateway"}
	}
	err := s.APS.Do(r.Context(), "DELETE", "gateways/"+esc(id), nil, nil)
	return M{"gatewayId": id, "result": "deleted"}, err
}

func (s *Server) keys(r *http.Request) (any, error) {
	q := r.URL.Query()
	env := q.Get("environment")
	if env == "" {
		return nil, bad("environment is required")
	}
	params := url.Values{}
	if t := q.Get("tag"); t != "" {
		params.Set("tag", t)
	}
	if k := q.Get("keySet"); k != "" {
		params.Set("key_set", k)
	}
	path := "namespaces/" + esc(r.PathValue("gateway")) + "/keys"
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	var keys M
	if err := s.Gateway[env].Do(r.Context(), "GET", path, nil, &keys); err != nil {
		return nil, err
	}
	publicOnly(keys)
	return keys, nil
}

func publicOnly(v any) {
	for _, item := range arr(v) {
		publicOnly(item)
	}
	for k, item := range obj(v) {
		switch k {
		case "private_key", "d", "p", "q", "dp", "dq", "qi", "oth", "k":
			delete(obj(v), k)
		case "jwk":
			if raw, ok := item.(string); ok {
				var key M
				if json.Unmarshal([]byte(raw), &key) != nil {
					delete(obj(v), k)
					continue
				}
				publicOnly(key)
				b, _ := json.Marshal(key)
				obj(v)[k] = string(b)
			} else {
				publicOnly(item)
			}
		default:
			publicOnly(item)
		}
	}
}

func (s *Server) runtime(r *http.Request) (any, error) {
	org, name, env := r.PathValue("org"), r.PathValue("name"), r.PathValue("env")
	cfg := s.Envs[env]
	filter := "owned"
	var input M
	if strings.HasSuffix(r.URL.Path, "/csr") {
		filter = "available"
		var err error
		input, err = body(r)
		if err != nil {
			return nil, err
		}
	}
	var groups []M
	if err := s.SDX.Do(r.Context(), "GET", "organizations/"+esc(org)+"/runtime-groups?filter="+filter, nil, &groups); err != nil {
		return nil, err
	}
	var rg M
	for _, g := range groups {
		if g["name"] == name && g["environment"] == env {
			rg = g
			break
		}
	}
	if rg == nil {
		return nil, bad("Runtime group not found")
	}
	var out M
	if filter == "owned" {
		host := str(rg["host"])
		if host == "" {
			return nil, bad("Missing runtime group host")
		}
		san := []string{host}
		if u, err := url.Parse(str(rg["sdxEndpoint"])); err == nil && u.Hostname() != "" && u.Hostname() != host {
			san = append(san, u.Hostname())
		}
		if err := (&data.Client{Base: cfg.CA}).Do(r.Context(), "POST", "tokens", M{"subject": host, "san": san}, &out); err != nil {
			return nil, err
		}
		if str(out["token"]) == "" {
			return nil, problem{502, "Invalid CA response"}
		}
		return M{"token": out["token"]}, nil
	}
	var orgs []M
	if err := s.SDX.Do(r.Context(), "GET", "catalog/organizations", nil, &orgs); err != nil {
		return nil, err
	}
	for _, o := range orgs {
		if o["name"] == org {
			member := obj(o["member"])
			class, id := str(member["memberClass"]), str(member["memberId"])
			if class == "" || id == "" {
				return nil, bad("Missing member identity")
			}
			payload := M{
				"country":       "CA",
				"org_name":      o["title"],
				"serial_number": strings.ToUpper(env) + "/" + class + "/" + strings.ToUpper(name),
				"common_name":   id,
				"san":           strings.ToLower(class + "-" + id + "." + name + "." + env + ".servers.sdx"),
			}
			for _, k := range []string{"requester_name", "requester_email"} {
				if v, ok := input[k]; ok {
					if _, ok := v.(string); !ok {
						return nil, bad("Invalid requester")
					}
					payload[k] = v
				}
			}
			err := (&data.Client{Base: cfg.Edge}).Do(r.Context(), "POST", "edge/"+esc(name)+"/csr", payload, &out)
			return out, err
		}
	}
	return nil, bad("Organization not found")
}

func subsystem(m M) M {
	org := str(obj(m["organization"])["name"])
	if org == "" {
		org = "unknown"
	}
	return M{"id": m["clientId"], "name": m["name"], "organization": org, "description": str(m["description"])}
}

func (s *Server) integration(r *http.Request) (any, error) {
	id := r.PathValue("id")
	var rows []M
	if err := s.SDX.Do(r.Context(), "GET", "catalog/subsystems?integrationClientId="+url.QueryEscape(id), nil, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if slices.Contains(arr(row["integrationClientIds"]), any(id)) {
			out := subsystem(row)
			out["status"] = "registered"
			return out, nil
		}
	}
	return M{"status": "unregistered"}, nil
}

func (s *Server) catalog(r *http.Request) (any, error) {
	env := r.URL.Query().Get("environment")
	if env == "" {
		return nil, bad("environment is required")
	}
	var rows []M
	if err := s.SDX.Do(r.Context(), "GET", "catalog/services", nil, &rows); err != nil {
		return nil, err
	}
	out := []M{}
	index := map[string]M{}
	for _, row := range rows {
		if row["environment"] != env {
			continue
		}
		sub := obj(row["subsystem"])
		id := str(sub["clientId"])
		v := index[id]
		if v == nil {
			v = subsystem(sub)
			v["environment"] = env
			index[id] = v
			out = append(out, v)
		}
		scopes := []M{}
		seen := map[string]M{}
		for _, op := range arr(row["operations"]) {
			for _, scope := range arr(obj(op)["scopes"]) {
				n := str(obj(scope)["name"])
				if seen[n] == nil {
					seen[n] = M{"label": n}
					scopes = append(scopes, seen[n])
				}
				seen[n]["description"] = str(obj(scope)["description"])
			}
		}
		v["services"] = append(
			arr(v["services"]),
			M{
				"name":    row["name"],
				"title":   row["title"],
				"version": row["version"],
				"summary": str(row["summary"]),
				"scopes":  scopes,
			},
		)
	}
	return out, nil
}
