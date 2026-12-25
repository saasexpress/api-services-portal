package controllers

import (
	"context"
	"maps"
	"net/url"
	"regexp"
	"strings"
)

var required = map[string][]string{
	consumer: {
		"connId",
		"clientId",
		"serviceId",
	}, provider: {"connId", "clientId", "serviceId"}, access: {"connId", "clientId", "serviceId"},
	"sdx-service.r1": {
		"serviceId",
		"environment",
		"upstreamUrl",
	}, "sdx-service-ops.r1": {"serviceId", "environment", "upstreamUrl"},
	"sdx-keys.r1": {
		"organization",
		"environment",
	}, "sdx-runtime-group.r1": {"organization", "runtimeGroupName", "environment"}, "sdx-subsystem.r1": {"clientId"},
}

func (s *Server) connectionPatterns(ctx context.Context, id string, m, svc M, a string) ([]resourceSet, error) {
	if svc["environment"] != m["environment"] {
		return nil, bad("Service environment mismatch")
	}
	if a != "delete" {
		if err := s.authorize(ctx, m, svc, a); err != nil {
			return nil, err
		}
	}
	var sets []resourceSet
	for _, side := range []string{"client", "service"} {
		configs := patterns(m, side)
		for k, v := range configs {
			if obj(v) == nil ||
				!(side == "client" && (k == consumer || k == access) || side == "service" && k == provider) {
				return nil, bad("Unexpected connection pattern")
			}
		}
		for _, k := range []string{consumer, access, provider} {
			if !has(configs, k) {
				continue
			}
			params := maps.Clone(obj(configs[k]))
			params["clientId"] = m["clientId"]
			params["serviceId"] = m["serviceId"]
			params["connId"] = id
			set, err := s.buildPattern(ctx, k, params, a)
			if err != nil {
				return nil, err
			}
			sets = append(sets, set)
		}
	}
	return sets, nil
}

func (s *Server) buildPattern(ctx context.Context, name string, p M, a string) (resourceSet, error) {
	var set resourceSet
	if required[name] == nil {
		return set, invalid("Unsupported pattern")
	}
	for _, k := range required[name] {
		if clean(p[k]) == "" {
			return set, invalid("Missing " + k)
		}
	}
	switch name {
	case "sdx-keys.r1":
		return s.keyPattern(ctx, p, a)
	case "sdx-runtime-group.r1":
		return s.runtimePattern(ctx, p)
	case "sdx-service.r1", "sdx-service-ops.r1":
		return s.servicePattern(ctx, p, name == "sdx-service-ops.r1")
	}
	sub, err := s.get(ctx, "catalog/subsystems/"+esc(str(p["clientId"])))
	if err != nil {
		return set, err
	}
	client, err := s.client(ctx, sub)
	if err != nil {
		return set, err
	}
	set.Gateway = field(client, "gateway", "id")
	if set.Gateway == "" {
		return set, invalid("Missing client gateway")
	}
	if name == "sdx-subsystem.r1" {
		base := M{
			"name":         client["name"],
			"organization": field(client, "organization", "name"),
			"description":  fallback(str(client["description"]), str(client["clientId"])+" subsystem"),
		}
		app := maps.Clone(base)
		app["kind"] = "Application"
		app["namespace"] = set.Gateway
		base["kind"] = "Product"
		envs := []M{}
		for _, env := range []string{"dev", "test", "prod"} {
			envs = append(envs, M{"name": env, "flow": "protected-externally"})
		}
		base["environments"] = envs
		set.Documents = []M{app, base}
		return set, nil
	}
	svc, err := s.service(ctx, str(p["serviceId"]))
	if err != nil {
		return set, err
	}
	if name == access {
		return s.accessPattern(ctx, p, a, client, svc)
	}
	return s.peer(ctx, p, a, name == consumer, client, svc)
}

func (s *Server) client(ctx context.Context, sub M) (M, error) {
	return s.get(ctx, "organizations/"+esc(field(sub, "organization", "name"))+"/clients/"+esc(str(sub["name"])))
}

func (s *Server) owned(ctx context.Context, org, name, env string) (M, error) {
	rows, err := s.rows(ctx, "organizations/"+esc(org)+"/runtime-groups?filter=owned")
	if err != nil {
		return nil, err
	}
	for _, g := range rows {
		if g["name"] == name && g["environment"] == env {
			return g, nil
		}
	}
	return nil, invalid("Runtime group not owned in this environment")
}

func runtimeFor(sub M, env string) M {
	for _, v := range arr(sub["runtimeGroups"]) {
		if obj(v)["environment"] == env {
			return obj(v)
		}
	}
	return nil
}

func (s *Server) override(ctx context.Context, ref, env string) (M, error) {
	parts := strings.Split(ref, ".")
	if len(parts) != 3 {
		return nil, invalid("Invalid runtime override")
	}
	rows, err := s.rows(ctx, "catalog/organizations")
	if err != nil {
		return nil, err
	}
	for _, org := range rows {
		if field(org, "member", "memberClass") == parts[0] && field(org, "member", "memberId") == parts[1] {
			return s.owned(ctx, str(org["name"]), parts[2], env)
		}
	}
	return nil, invalid("Runtime organization not found")
}

func (s *Server) accessPattern(ctx context.Context, p M, a string, client, svc M) (resourceSet, error) {
	gw := field(client, "gateway", "id")
	set := resourceSet{Gateway: gw}
	oauth := str(p["integrationClientId"])
	var full M
	groups := []M{}
	if oauth == "" {
		rows, err := s.rows(ctx, connections(field(client, "organization", "name")))
		if err != nil {
			return set, err
		}
		var connection M
		for _, c := range rows {
			if c["id"] == p["connId"] {
				connection = c
				break
			}
		}
		integration, _ := identity(connection)
		exclude := ""
		if a == "delete" {
			exclude = str(p["connId"])
		}
		full, err = s.snapshot(ctx, integration, "", "approved", exclude)
		if err != nil {
			return set, err
		}
		oauth = str(full["clientId"])
		if oauth == "" {
			return set, invalid("Missing integration client")
		}
		for _, server := range arr(full["resourceServers"]) {
			if obj(server)["environment"] == connection["environment"] {
				set.Delete = "apply"
				for _, v := range arr(obj(server)["services"]) {
					groups = append(groups, M{"group": obj(v)["name"]})
				}
			}
		}
	}
	groups = append(groups, M{"group": client["clientId"]})
	set.Documents = []M{
		{
			"kind":      "GatewayConsumer",
			"username":  oauth,
			"custom_id": oauth,
			"tags": []any{
				"ns." + gw + ".consumer-" + oauth,
				"client:" + str(client["clientId"]),
				"sdx",
				"acl",
			},
			"acls": groups,
		},
	}
	if full != nil {
		full["kind"] = "IntegrationAllowedServices"
		set.Documents = append(set.Documents, full)
	}
	doc := M{
		"kind":        "ServiceAccess",
		"name":        str(p["connId"]) + ":" + str(svc["name"]),
		"consumer":    oauth,
		"application": M{"name": client["name"], "namespace": gw},
		"product": M{
			"gatewayId":   field(svc, "subsystem", "gateway", "id"),
			"name":        field(svc, "subsystem", "name"),
			"environment": svc["environment"],
		},
	}
	if a == "delete" {
		doc["_action"] = "delete"
	}
	set.Documents = append(set.Documents, doc)
	return set, nil
}

func plugin(name string, tags []any, config M) M {
	return M{"name": name, "tags": tags, "config": config}
}

func hello(tags []any) []M {
	return []M{
		plugin(
			"request-termination",
			tags,
			M{"status_code": 200, "content_type": "application/json", "body": `{"message":"peer-to-peer ok"}`},
		),
	}
}

func (s *Server) peer(ctx context.Context, p M, a string, isClient bool, c, svc M) (resourceSet, error) {
	var set resourceSet
	env, id, service, client := str(svc["environment"]), str(p["connId"]), str(svc["name"]), str(c["clientId"])
	sub := obj(svc["subsystem"])
	orgService, err := s.get(
		ctx,
		"organizations/"+esc(field(sub, "organization", "name"))+"/oas-services/"+esc(service),
	)
	if err != nil {
		return set, err
	}
	server, err := s.client(ctx, sub)
	if err != nil {
		return set, err
	}
	cr, sr := runtimeFor(c, env), runtimeFor(server, env)
	if cr == nil || sr == nil {
		return set, invalid("Missing runtime group")
	}
	if ref := str(p["clientRuntimeOverride"]); ref != "" {
		cr, err = s.override(ctx, ref, env)
		if err != nil {
			return set, err
		}
	}
	side, rg, owner := "p", sr, sub
	if isClient {
		side, rg, owner = "c", cr, c
	}
	gw := field(owner, "gateway", "id")
	if gw == "" {
		return set, invalid("Missing gateway")
	}
	set.Gateway = gw
	tags := []any{"ns." + gw + "." + id + "." + side, "sdx"}
	name := "sdx.p2p." + id + "." + side + "." + service
	prefix := "sdx/0/" + service
	doc := M{
		"kind":    "GatewayService",
		"name":    name,
		"tags":    append(tags, "service:"+service, "client:"+client),
		"retries": 0,
	}
	route := M{
		"name":    name,
		"tags":    tags,
		"paths":   []string{"/" + prefix},
		"methods": []string{"DELETE", "GET", "POST", "PUT"},
		"headers": M{"X-Client-Id": []string{client}},
	}
	set.Documents = []M{doc}
	plugins := []M{}
	if isClient {
		u, err := url.Parse(str(cr["consumerEndpoint"]))
		if err != nil || u.Hostname() == "" {
			return set, invalid("Invalid consumer endpoint")
		}
		route["hosts"] = []string{u.Hostname()}
		route["strip_path"] = p["stripPath"] == true
		route["protocols"] = []string{"http"}
		if u.Scheme == "https" {
			route["protocols"] = []string{"https", "http"}
		}
		doc["routes"] = []M{route}
		doc["tags"] = append(arr(doc["tags"]), "rghost:"+str(cr["host"]))
		doc["url"] = sr["sdxEndpoint"]
		if p["tlsVerify"] != nil {
			doc["tls_verify"] = p["tlsVerify"] != "false"
		}
		plugins = append(
			plugins,
			plugin(
				"request-transformer",
				tags,
				M{
					"remove": M{"headers": []string{"X-Client-Id", "X-SDX-Client-Subsystem-Id", "X-Service-Id"}},
					"add": M{
						"headers": []string{
							"X-Client-Id:" + client,
							"X-SDX-Client-Subsystem-Id:" + client,
							"X-Service-Id:" + service,
						},
					},
					"replace": M{"headers": []string{"Host:" + str(sr["host"])}},
				},
			),
		)
		set.Documents = append(
			set.Documents,
			M{
				"kind": "Information",
				"data": M{
					"endpoint": strings.TrimRight(u.String(), "/") + "/" + prefix,
					"spec":     "/catalog/services/" + service + "/oas-spec",
				},
			},
		)
	} else {
		upstream := fallback(str(orgService["upstreamUrl"]), str(p["upstreamUrl"]))
		if upstream == "" {
			return set, invalid("Missing upstream URL")
		}
		doc["url"] = upstream
		route["name"] = name + ".UPSTREAM"
		route["hosts"] = []any{sr["host"]}
		route["snis"] = route["hosts"]
		route["protocols"] = []string{"https"}
		if p["useSni"] == "false" {
			route["snis"] = []string{}
		}
		if p["use_sni"] == "false" {
			route["protocols"] = []string{"http"}
		}
		obj(route["headers"])["X-Service-Id"] = []string{service}
		h := maps.Clone(route)
		h["name"] = name + ".HELLO"
		h["paths"] = []string{"/" + prefix + "/hello"}
		h["methods"] = []string{"GET"}
		h["plugins"] = hello(tags)
		route["strip_path"] = true
		doc["routes"] = []M{route, h}
	}
	upgrades := obj(p["upgrades"])
	if a != "delete" && has(upgrades, "counterSign") {
		if err := s.checkSigning(ctx, owner, env); err != nil {
			return set, err
		}
	}
	extra, err := s.plugins(side, tags, upgrades, owner, rg, service, str(cr["host"]))
	doc["plugins"] = append(plugins, extra...)
	return set, err
}

var param = regexp.MustCompile(`\{([^}]+)\}`)

func kongPath(path string) string {
	if !param.MatchString(path) {
		return path
	}
	b := "~"
	start := 0
	for _, loc := range param.FindAllStringSubmatchIndex(path, -1) {
		b += regexp.QuoteMeta(path[start:loc[0]]) + "(?<" + path[loc[2]:loc[3]] + ">[^/]+)"
		start = loc[1]
	}
	return b + regexp.QuoteMeta(path[start:]) + "$"
}

func (s *Server) servicePattern(ctx context.Context, p M, ops bool) (resourceSet, error) {
	var set resourceSet
	catalog, err := s.rows(ctx, "catalog/services")
	if err != nil {
		return set, err
	}
	var svc M
	for _, v := range catalog {
		if v["name"] == p["serviceId"] {
			svc = v
		}
	}
	if svc == nil {
		return set, invalid("Unknown service")
	}
	sub, err := s.client(ctx, obj(svc["subsystem"]))
	if err != nil {
		return set, err
	}
	rg := runtimeFor(sub, str(p["environment"]))
	gw := field(sub, "gateway", "id")
	if rg == nil || gw == "" {
		return set, invalid("Missing gateway or runtime group")
	}
	id, host := str(svc["name"]), str(rg["host"])
	name := "sdx.sys." + id
	tags := []any{"ns." + gw + ".svc-" + id, "subsystem:" + str(sub["clientId"]), "sdx"}
	routes := []M{}
	operations := arr(svc["operations"])
	if !ops || operations == nil {
		operations = []any{M{"operationId": "all"}}
	}
	for _, v := range append(operations, M{"operationId": "hello", "path": "/hello", "method": "GET", "synthetic": true}) {
		op := obj(v)
		key := str(op["operationId"])
		path := str(op["path"])
		methods := []string{str(op["method"])}
		if key == "all" {
			path = "/"
			methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
		}
		if !strings.HasPrefix(path, "/") {
			return set, invalid("Invalid operation path")
		}
		route := M{
			"name":      name + "." + key,
			"tags":      append(tags, "service:"+id, "operation:"+key),
			"hosts":     []string{host},
			"snis":      []string{host},
			"paths":     []string{kongPath(path)},
			"methods":   methods,
			"headers":   M{"X-Service-Id": []string{id}},
			"protocols": []string{"https"},
		}
		if p["useSni"] == "false" {
			route["snis"] = []string{}
			route["protocols"] = []string{"http"}
		}
		if op["synthetic"] == true {
			route["plugins"] = hello(tags)
		} else {
			route["strip_path"] = false
		}
		routes = append(routes, route)
	}
	plugins, err := s.plugins("service", tags, obj(p["upgrades"]), sub, rg, id, "")
	set.Gateway = gw
	set.Documents = []M{
		{
			"kind":    "GatewayService",
			"name":    name,
			"tags":    append(tags, "service:"+id, "rghost:"+host),
			"url":     p["upstreamUrl"],
			"retries": 0,
			"routes":  routes,
			"plugins": plugins,
		},
	}
	return set, err
}
