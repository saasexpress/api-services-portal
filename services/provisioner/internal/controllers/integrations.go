package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

const onboarding = "integrationAccessRequest-subsystemLinking"

// Serialize completion so concurrent retries cannot submit the held request twice.
var completionLock sync.Mutex

func clean(v any) string { return strings.TrimSpace(str(v)) }
func parse(v any) M {
	if x := obj(v); x != nil {
		return x
	}
	var m M
	json.Unmarshal([]byte(str(v)), &m)
	return m
}

func (s *Server) registered(ctx context.Context, id string) (M, error) {
	rows, err := s.rows(ctx, "catalog/subsystems?integrationClientId="+url.QueryEscape(id))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if slices.Contains(arr(row["integrationClientIds"]), any(id)) {
			if field(row, "organization", "name") == "" || str(row["clientId"]) == "" {
				return nil, problem{404, "Missing subsystem organization"}
			}
			return row, nil
		}
	}
	return nil, nil
}

func (s *Server) task(ctx context.Context, id string) (M, M, error) {
	var rows []M
	if err := s.Feed.Do(ctx, "GET", "Task/ref/"+esc("css-onboarding:"+id), nil, &rows); err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, nil
	}
	task := rows[0]
	blob := parse(task["jsonBlob"])
	if task["type"] != onboarding || blob["integrationId"] != id || clean(blob["submissionId"]) == "" ||
		obj(blob["request"]) == nil {
		return nil, nil, conflict("Invalid onboarding task")
	}
	return task, blob, nil
}

func (s *Server) complete(r *http.Request) (any, error) {
	completionLock.Lock()
	defer completionLock.Unlock()
	ctx, id := r.Context(), r.PathValue("id")
	task, blob, err := s.task(ctx, id)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, problem{404, "Onboarding task not found"}
	}
	result := obj(blob["results"])
	if task["status"] == "processed" && result != nil {
		return result, nil
	}
	if task["status"] != "pending" {
		return nil, conflict("Onboarding task is not pending")
	}
	sub, err := s.registered(ctx, id)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, conflict("Integration is not registered")
	}
	if result == nil {
		in := obj(blob["request"])
		requests, err := s.normalize(ctx, in)
		if err != nil {
			return nil, err
		}
		result, err = s.reconcile(ctx, id, str(blob["submissionId"]), sub, in, requests)
		if err != nil {
			return nil, err
		}
		blob["results"] = result
	}
	stored := M{
		"type":     onboarding,
		"ref":      "css-onboarding:" + id,
		"title":    task["title"],
		"status":   "processed",
		"jsonBlob": blob,
	}
	if err = s.Feed.Do(ctx, "PUT", "Task", stored, nil); err != nil {
		stored["status"] = "pending"
		s.Feed.Do(ctx, "PUT", "Task", stored, nil)
		return nil, err
	}
	s.integrationEvent(ctx, id, sub, obj(blob["request"]), result, false)
	return result, nil
}

func (s *Server) submit(r *http.Request) (out any, err error) {
	ctx, id := r.Context(), strings.TrimSpace(r.PathValue("id"))
	in, err := body(r)
	if err != nil {
		return nil, err
	}
	user := obj(in["requester"])
	if id == "" || clean(user["email"]) == "" || clean(user["displayName"]) == "" ||
		clean(in["privacyZone"]) == "" {
		return nil, bad("Missing integration requester or privacy zone")
	}
	submission := fmt.Sprintf("submission-%d-%s", time.Now().UnixMilli(), uuid()[:8])
	outcome := "failed"
	defer func() {
		email := strings.ToLower(clean(user["email"]))
		payload, _ := json.Marshal(in)
		status := "success"
		if err != nil {
			status = "failed"
		}
		event := M{
			"id":      uuid(),
			"type":    "IntegrationAccessRequest",
			"action":  "create",
			"result":  status,
			"name":    "Integration access request",
			"message": "Integration access request for " + id + " " + outcome,
			"refId":   submission,
			"context": M{
				"message": "Integration access request for {client} {action}",
				"params": M{
					"actor":        clean(user["displayName"]),
					"client":       id,
					"action":       outcome,
					"submissionId": submission,
				},
			},
			"blob":       []M{{"id": uuid(), "type": "json", "blob": string(payload)}},
			"filterKey1": "personal:" + email,
		}
		s.Feed.Do(ctx, "PUT", "Activity", event, nil)
	}()
	requests, err := s.normalize(ctx, in)
	if err != nil {
		return nil, err
	}
	sub, err := s.registered(ctx, id)
	if err != nil {
		return nil, err
	}
	hold := sub == nil
	if !hold {
		task, blob, err := s.task(ctx, id)
		if err != nil {
			return nil, err
		}
		hold = task["status"] == "pending" && blob["results"] == nil
	}
	if hold {
		results := M{}
		for _, req := range requests {
			results[req.name] = "held for onboarding"
		}
		task := M{
			"ref":      "css-onboarding:" + id,
			"type":     onboarding,
			"status":   "pending",
			"title":    "Onboard " + id + " (" + str(user["displayName"]) + ")",
			"jsonBlob": M{"integrationId": id, "submissionId": submission, "request": in},
		}
		if err = s.Feed.Do(ctx, "PUT", "Task", task, nil); err != nil {
			return nil, err
		}
		outcome = "held for onboarding"
		return M{"submissionId": submission, "results": results}, nil
	}
	result, err := s.reconcile(ctx, id, submission, sub, in, requests)
	s.integrationEvent(ctx, id, sub, in, result, err != nil)
	if err == nil {
		outcome = "processed"
	}
	return result, err
}

func (s *Server) integrationEvent(ctx context.Context, id string, sub, in, result M, failed bool) {
	o := outcome{Results: []M{result}}
	if failed {
		o.Failed = 1
	}
	s.activity(
		ctx,
		"IntegrationAccessRequest",
		"update",
		"Integration access request for "+id+" submitted",
		"org:"+field(sub, "organization", "name"),
		"sdxClient:"+str(sub["clientId"]),
		"",
		M{"integrationId": id, "request": in},
		o,
	)
}

type grant struct {
	name, env, provider, version string
	scopes                       []string
	svc                          M
}

func scopeList(v any) ([]string, error) {
	raw, ok := v.([]any)
	if !ok {
		return nil, bad("Expected scopes")
	}
	names := map[string]bool{}
	for _, item := range raw {
		n := clean(item)
		if n == "" {
			return nil, bad("Invalid scope")
		}
		names[n] = true
	}
	return append([]string{}, slices.Sorted(maps.Keys(names))...), nil
}

func (g grant) valid() bool {
	if g.svc["name"] != g.name || g.svc["environment"] != g.env ||
		field(g.svc, "subsystem", "clientId") != g.provider ||
		g.provider == "" {
		return false
	}
	declared := map[string]bool{}
	for _, op := range arr(g.svc["operations"]) {
		for _, scope := range arr(obj(op)["scopes"]) {
			declared[str(obj(scope)["name"])] = true
		}
	}
	for _, n := range g.scopes {
		if !declared[n] {
			return false
		}
	}
	return true
}

func (s *Server) normalize(ctx context.Context, in M) ([]grant, error) {
	if clean(in["clientId"]) == "" || policies[str(in["policyVersion"])] == nil ||
		arr(in["resourceServers"]) == nil {
		return nil, bad("Invalid client, policy or resource servers")
	}
	all := map[string]grant{}
	for _, v := range arr(in["resourceServers"]) {
		server := obj(v)
		env, id := clean(server["environment"]), clean(server["id"])
		if env == "" || id == "" || arr(server["services"]) == nil {
			return nil, bad("Invalid resource server")
		}
		for _, item := range arr(server["services"]) {
			req := obj(item)
			name := clean(req["name"])
			version := clean(req["version"])
			if name == "" || has(req, "version") && version == "" {
				return nil, bad("Invalid service name or version")
			}
			scopes, err := scopeList(req["scopes"])
			if err != nil {
				return nil, err
			}
			key := env + "\x00" + id + "\x00" + name
			g, ok := all[key]
			if !ok {
				svc, err := s.service(ctx, name)
				if err == data.Status(404) {
					return nil, bad("Service not found")
				}
				if err != nil {
					return nil, err
				}
				g = grant{name, env, id, str(svc["version"]), []string{}, svc}
			}
			if version != "" && version != g.version {
				return nil, bad("Service version does not match catalog")
			}
			g.scopes = append(g.scopes, scopes...)
			slices.Sort(g.scopes)
			g.scopes = slices.Compact(g.scopes)
			if !g.valid() {
				return nil, bad("Service or scopes do not match catalog")
			}
			all[key] = g
		}
	}
	var result []grant
	for _, k := range slices.Sorted(maps.Keys(all)) {
		result = append(result, all[k])
	}
	return result, nil
}

func connections(org string) string { return "organizations/" + esc(org) + "/connections" }
func identity(c M) (string, string) {
	client := obj(obj(c["requesterDetails"])["client"])
	return clean(client["integrationId"]), clean(client["clientId"])
}

func (s *Server) reconcile(ctx context.Context, id, submission string, sub, in M, requests []grant) (M, error) {
	org := field(sub, "organization", "name")
	client := clean(in["clientId"])
	version := str(in["policyVersion"])
	rows, err := s.rows(ctx, connections(org))
	if err != nil {
		return nil, err
	}
	type change struct {
		method, path string
		payload      M
	}
	var plan []change
	results := M{}
	envs := map[string]bool{}
	for _, g := range requests {
		envs[g.env] = true
	}
	for _, c := range rows {
		integration, _ := identity(c)
		if c["clientId"] == sub["clientId"] && integration == id {
			envs[str(c["environment"])] = true
		}
	}
	existing := map[string]M{}
	for _, c := range rows {
		if c["clientId"] != sub["clientId"] {
			continue
		}
		integration, oauth := identity(c)
		if envs[str(c["environment"])] && integration != "" && oauth != "" &&
			(integration != id || oauth != client) {
			return nil, conflict("Conflicting OAuth client identity")
		}
		name := str(c["serviceId"])
		if existing[name] != nil {
			return nil, conflict("Duplicate connection")
		}
		existing[name] = c
	}
	for _, g := range requests {
		defaults, err := s.baseline(ctx, version, g.svc)
		if err != nil {
			return nil, err
		}
		details := M{
			"submissionId": submission,
			"requester": M{
				"name":  field(in, "requester", "displayName"),
				"email": field(in, "requester", "email"),
			},
			"scopes": g.scopes,
			"client": M{"integrationId": id, "clientId": client, "privacyZone": in["privacyZone"]},
			"service": M{
				"clientId":    g.provider,
				"privacyZone": field(g.svc, "subsystem", "privacyZone"),
				"version":     g.version,
			},
		}
		payload := M{"clientId": sub["clientId"], "serviceId": g.name, "requesterDetails": details}
		c := existing[g.name]
		delete(existing, g.name)
		if c == nil {
			maps.Copy(payload, defaults)
			payload["environment"] = g.env
			payload["policyVersion"] = version
			plan = append(plan, change{"PUT", connections(org), payload})
			results[g.name] = "submitted approval request"
			continue
		}
		integration, oauth := identity(c)
		providerOrg := field(g.svc, "subsystem", "organization", "name")
		if c["environment"] != g.env || integration != id || oauth != client || c["policyVersion"] != version ||
			providerOrg == "" {
			return nil, conflict("Existing connection identity, environment or policy differs")
		}
		old := obj(c["requesterDetails"])
		scopes, err := scopeList(old["scopes"])
		if err != nil {
			return nil, conflict("Invalid stored scopes")
		}
		oldVersion := field(old, "service", "version")
		changed := oldVersion != "" && oldVersion != g.version
		approved := c["isApproved"] == true
		if slices.Equal(scopes, g.scopes) && !changed {
			results[g.name] = "pending approval"
			if approved {
				results[g.name] = "already approved"
			}
			if approved && c["isActive"] == false {
				if clean(c["id"]) == "" {
					return nil, conflict("Missing connection id")
				}
				plan = append(
					plan,
					change{
						"POST",
						connections(providerOrg) + "/" + esc(str(c["id"])) + "/lifecycle",
						M{"action": "activate"},
					},
				)
				results[g.name] = "reactivated approved connection"
			} else if oldVersion == "" {
				payload["isApproved"] = approved
				plan = append(plan, change{"PUT", connections(providerOrg), payload})
			}
			continue
		}
		payload["isApproved"] = false
		plan = append(plan, change{"PUT", connections(org), payload})
		results[g.name] = changeMessage(approved, scopes, g.scopes, changed)
	}
	for _, name := range slices.Sorted(maps.Keys(existing)) {
		c := existing[name]
		integration, oauth := identity(c)
		if integration != id || oauth != client {
			continue
		}
		if name == "" || clean(c["id"]) == "" || c["isApproved"] != true && c["isActive"] == true {
			return nil, conflict("Cannot remove omitted connection")
		}
		path := connections(org) + "/" + esc(str(c["id"]))
		results[name] = "deleted pending request"
		if c["isApproved"] == true {
			path += "?action=revoke"
			results[name] = "revoked approved connection"
		}
		plan = append(plan, change{"DELETE", path, nil})
	}
	// Validate the complete replacement before mutating any connection.
	for _, op := range plan {
		if err = s.SDX.Do(ctx, op.method, op.path, op.payload, nil); err != nil {
			return nil, err
		}
	}
	return M{"submissionId": submission, "results": results}, nil
}

func changeMessage(approved bool, old, next []string, version bool) string {
	var changes []string
	if !approved {
		if !slices.Equal(old, next) {
			changes = append(changes, "scopes")
		}
		if version {
			changes = append(changes, "version")
		}
		return "updated " + strings.Join(changes, " and ") + ", pending approval"
	}
	for _, n := range next {
		if !slices.Contains(old, n) {
			changes = append(changes, "added scopes")
			break
		}
	}
	if version {
		changes = append(changes, "updated version")
	}
	for _, n := range old {
		if !slices.Contains(next, n) {
			if len(changes) == 0 {
				return "revoked scopes applied"
			}
			return "revoked scopes applied; " + strings.Join(changes, " and ") + " submitted for re-approval"
		}
	}
	return strings.Join(changes, " and ") + ", submitted for re-approval"
}

func (s *Server) allowed(r *http.Request) (any, error) {
	q := r.URL.Query()
	env, status := q.Get("environment"), q.Get("status")
	if env == "" || !slices.Contains([]string{"approved", "pending"}, status) {
		return nil, bad("environment and status are required")
	}
	return s.snapshot(r.Context(), r.PathValue("id"), env, status, "")
}

func (s *Server) snapshot(ctx context.Context, id, env, status, exclude string) (M, error) {
	if id == "" {
		return nil, bad("Missing integration id")
	}
	if status == "pending" {
		task, blob, err := s.task(ctx, id)
		if err != nil {
			return nil, err
		}
		if task["status"] == "pending" && blob["results"] == nil {
			in := obj(blob["request"])
			grants, err := s.normalize(ctx, in)
			if err != nil {
				return nil, err
			}
			return snapshot(id, clean(in["clientId"]), str(blob["submissionId"]), env, grants), nil
		}
	}
	sub, err := s.registered(ctx, id)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, bad("Integration not found")
	}
	rows, err := s.rows(ctx, connections(field(sub, "organization", "name")))
	if err != nil {
		return nil, err
	}
	var selected, all []M
	for _, c := range rows {
		integration, _ := identity(c)
		if integration != id || c["clientId"] != sub["clientId"] {
			continue
		}
		all = append(all, c)
		if (env == "" || c["environment"] == env) && (exclude == "" || c["id"] != exclude) {
			selected = append(selected, c)
		}
	}
	empty := len(selected) == 0
	if empty {
		selected = all
	}
	client, submission := "", ""
	var grants []grant
	seen := map[string]bool{}
	for _, c := range selected {
		_, oauth := identity(c)
		if oauth == "" || client != "" && client != oauth {
			return nil, conflict("Ambiguous integration identity")
		}
		client = oauth
		if !empty {
			name := str(c["serviceId"])
			if seen[name] {
				return nil, conflict("Duplicate service connection")
			}
			seen[name] = true
			if status == "pending" {
				proposal := parse(c["proposedConfiguration"])
				if len(proposal) > 0 {
					c = maps.Clone(c)
					maps.Copy(c, proposal)
				} else if c["isApproved"] == true {
					continue
				}
			} else if c["isApproved"] != true {
				continue
			}
		}
		req := obj(c["requesterDetails"])
		submission = max(submission, clean(req["submissionId"]))
		if empty {
			continue
		}
		name := str(c["serviceId"])
		svc, err := s.service(ctx, name)
		if err != nil {
			return nil, err
		}
		scopes, err := scopeList(req["scopes"])
		if err != nil {
			return nil, conflict("Invalid stored scopes")
		}
		provider := field(svc, "subsystem", "clientId")
		prior := field(req, "service", "clientId")
		g := grant{
			name,
			str(c["environment"]),
			provider,
			fallback(field(req, "service", "version"), str(svc["version"])),
			scopes,
			svc,
		}
		if !g.valid() || prior != "" && prior != provider || clean(svc["version"]) == "" {
			return nil, conflict("Catalog changed after approval")
		}
		grants = append(grants, g)
	}
	return snapshot(id, client, fallback(submission, "unknown"), env, grants), nil
}

func snapshot(id, client, submission, env string, grants []grant) M {
	rows := map[string]M{}
	servers := []any{}
	slices.SortFunc(grants, func(a, b grant) int { return strings.Compare(a.name, b.name) })
	for _, g := range grants {
		if env != "" && env != g.env {
			continue
		}
		key := g.env + "\x00" + g.provider
		if rows[key] == nil {
			rows[key] = M{"id": g.provider, "environment": g.env}
		}
		rows[key]["services"] = append(
			arr(rows[key]["services"]),
			M{"name": g.name, "scopes": g.scopes, "version": g.version},
		)
	}
	for _, k := range slices.Sorted(maps.Keys(rows)) {
		servers = append(servers, rows[k])
	}
	return M{"clientId": client, "integrationId": id, "submissionId": submission, "resourceServers": servers}
}
