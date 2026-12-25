package business

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

var RuntimeMissing = errors.New("Runtime group does not exist")
var MissingClient = errors.New("Subsystem not found")

func (g Gateways) EdgeRuntimes(ctx context.Context, org, name string, hosted bool) ([]map[string]any, error) {
	raw, err := g.Store.RuntimeGroups(ctx, org, hosted)
	if err != nil {
		return nil, err
	}
	var all []map[string]any
	if err = json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, row := range all {
		if row["name"] == name {
			out = append(out, row)
		}
	}
	if len(out) == 0 {
		return nil, RuntimeMissing
	}
	return out, nil
}
func (g Gateways) EdgeClient(ctx context.Context, org, name string) (map[string]any, error) {
	rows, err := g.Store.SDXCatalog(ctx, org, "", "", false)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row["name"] == name {
			return row, nil
		}
	}
	return nil, MissingClient
}
func (g Gateways) RegisterEdge(ctx context.Context, pat, subject, org, runtime, subsystem string) (string, error) {
	edge := data.EdgeGateway{Org: org, Runtime: runtime, Subsystem: subsystem, Domains: []string{}}
	if runtime == "" && subsystem == "" {
		rows, err := g.Store.SDXCatalog(ctx, "", org, "", true)
		if err != nil {
			return "", err
		}
		if len(rows) != 1 {
			return "", Forbidden
		}
		m := object(rows[0]["member"])
		id := stringValue(m["memberClass"]) + "-" + stringValue(m["memberId"])
		edge.ID = "sdx-o-" + strings.ToLower(id)
		edge.Display = "SDX - " + strings.Replace(id, "-", ".", 1)
	} else {
		groups, err := g.EdgeRuntimes(ctx, org, runtime, subsystem != "")
		if err != nil {
			return "", err
		}
		edge.ID = stringValue(groups[0]["gatewayId"])
		edge.Display = "SDX - Edge " + runtime
		for _, row := range groups {
			u, err := url.Parse(stringValue(row["consumerEndpoint"]))
			if err != nil || u.Hostname() == "" {
				return "", BadEndpoint
			}
			edge.Domains = append(edge.Domains, stringValue(row["host"]), u.Hostname())
		}
		if extra := os.Getenv("SDX_RESERVED_DOMAINS"); extra != "" {
			edge.Domains = append(edge.Domains, strings.Split(extra, ",")...)
		}
		if subsystem != "" {
			record, err := g.EdgeClient(ctx, org, subsystem)
			if err != nil {
				return "", err
			}
			edge.ClientID = stringValue(record["clientId"])
			edge.ID = stringValue(object(record["gateway"])["id"])
			edge.Display = "SDX - " + subsystem
			if !consumerName.MatchString(edge.ClientID) {
				return "", Forbidden
			}
		}
	}
	if subject == "" || !organizationName.MatchString(edge.ID) || !strings.HasPrefix(edge.ID, "sdx-") {
		return "", Forbidden
	}
	return edge.ID, g.KC.RegisterEdge(ctx, pat, subject, edge)
}
func (g Gateways) Clients(ctx context.Context, pat, org, name string) ([]map[string]any, error) {
	all, err := g.Store.SDXCatalog(ctx, org, "", "", false)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, item := range all {
		if name != "" && item["name"] != name {
			continue
		}
		group, err := g.KC.Group(ctx, pat, stringValue(object(item["gateway"])["id"]))
		if err == data.Status(404) && name == "" {
			continue
		}
		if err != nil {
			return nil, err
		}
		if group.Value("org") != org || group.Value("perm-data-plane") != "sdx-edge" {
			return nil, Forbidden
		}
		item["runtimeGroups"], err = g.EdgeRuntimes(ctx, org, group.Value("perm-runtime-group"), true)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

type PatternParameters struct{ RuntimeGroupName, Environment, PublicKeyPem, Operation, TargetKid, Kid, ClientID, ServiceID, UpstreamURL string }

// Bind every external identifier to the authorized organization before invoking
// the provisioner. Never forward arbitrary parameters or a body-supplied org.
func (g Gateways) ApplyPattern(ctx context.Context, org, pattern, action string, p PatternParameters) (map[string]any, error) {
	params := map[string]any{"organization": org}
	if p.Environment != "" {
		params["environment"] = p.Environment
	}
	entity, target := "OrganizationKey", org
	switch {
	case pattern == "sdx-service.r1":
		if p.ServiceID == "" {
			return nil, Forbidden
		}
		rows, err := g.Store.Specs(ctx, org, p.ServiceID)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 || rows[0]["environment"] != p.Environment {
			return nil, Forbidden
		}
		params["serviceId"] = p.ServiceID
		if p.UpstreamURL != "" {
			u, err := url.Parse(p.UpstreamURL)
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, BadEndpoint
			}
			params["upstreamUrl"] = p.UpstreamURL
		}
	case pattern == "sdx-runtime-group.r1" || p.RuntimeGroupName != "":
		if p.ClientID != "" || pattern == "sdx-subsystem.r1" {
			return nil, Forbidden
		}
		if _, err := g.Store.RuntimeEndpoint(ctx, org, p.RuntimeGroupName, p.Environment, false); err != nil {
			return nil, RuntimeMissing
		}
		params["runtimeGroupName"] = p.RuntimeGroupName
		entity, target = "RuntimeGroupKey", p.RuntimeGroupName
	case pattern == "sdx-subsystem.r1" || p.ClientID != "":
		if p.ClientID == "" {
			return nil, Forbidden
		}
		rows, err := g.Store.SDXCatalog(ctx, org, p.ClientID, "", false)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, Forbidden
		}
		params["clientId"] = p.ClientID
		entity, target = "SubsystemKey", p.ClientID
	}
	if pattern == "sdx-keys.r1" {
		for k, v := range map[string]string{"publicKeyPem": p.PublicKeyPem, "operation": p.Operation, "targetKid": p.TargetKid, "kid": p.Kid} {
			if v != "" {
				params[k] = v
			}
		}
	}
	result, err := data.Pattern(ctx, pattern, action, params)
	if err != nil || pattern != "sdx-keys.r1" || (action != "apply" && action != "delete") {
		return result, err
	}
	op := "published"
	if entity == "RuntimeGroupKey" {
		if a := map[string]string{"add": "added", "rotate": "rotated", "replace": "replaced", "delete": "removed"}[stringValue(object(result["changes"])["operation"])]; a != "" {
			op = a
		}
	}
	if action == "delete" {
		op = "removed"
	}
	// Only include gateway change summaries in public activity.
	var changes []any
	if results, ok := result["results"].([]any); ok {
		for _, r := range results {
			row := object(r)
			if row["provider"] == "gwa" {
				changes = append(changes, map[string]any{"provider": "gwa", "details": map[string]any{"results": object(row["details"])["results"]}})
			}
		}
	}
	err = g.Store.SDXEvent(ctx, org, entity, op, map[string]any{"targetName": target, "environment": p.Environment}, map[string]any{"results": changes})
	return result, err
}
