package business

import (
	"context"
	"encoding/json"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"gopkg.in/yaml.v3"
	"regexp"
	"slices"
	"strings"
)

type SpecStore interface {
	SaveSpec(context.Context, string, data.Spec) (map[string]any, error)
	Specs(context.Context, string, string) ([]map[string]any, error)
	DeleteSpec(context.Context, string, string) error
}

var titlePunctuation = regexp.MustCompile("[^A-Z0-9[:space:]-]")
var serviceEnding = regexp.MustCompile("-(API|SERVICE|SERVICE-SVC|SERVICE-API|API-SERVICE|SERVICES|SVC)$")

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func array(v any) []any           { a, _ := v.([]any); return a }
func stringValue(v any) string    { a, _ := v.(string); return a }

func operations(doc map[string]any) []map[string]any {
	ops := []map[string]any{}
	paths := object(doc["paths"])
	names := []string{}
	for path := range paths {
		names = append(names, path)
	}
	slices.Sort(names)
	for _, path := range names {
		for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
			op := object(object(paths[path])[method])
			if op == nil {
				continue
			}
			security, ok := op["security"]
			if !ok {
				security = doc["security"]
			}
			tags := []string{}
			for _, tag := range array(op["tags"]) {
				if s, ok := tag.(string); ok {
					tags = append(tags, s)
				}
			}
			ops = append(ops, map[string]any{"operationId": op["operationId"], "path": path, "method": strings.ToUpper(method), "summary": stringValue(op["summary"]), "tags": tags, "scopes": scopes(doc, security)})
		}
	}
	return ops
}
func scopes(doc map[string]any, security any) []map[string]string {
	schemes := object(object(doc["components"])["securitySchemes"])
	out := []map[string]string{}
	found := map[string]bool{}
	for _, flow := range []string{"authorizationCode", "clientCredentials", "implicit", "password"} {
		for _, requirement := range array(security) {
			for scheme, required := range object(requirement) {
				config := object(schemes[scheme])
				if ref := stringValue(config["$ref"]); strings.HasPrefix(ref, "#/components/securitySchemes/") {
					config = object(schemes[strings.TrimPrefix(ref, "#/components/securitySchemes/")])
				}
				if config["type"] != "oauth2" {
					continue
				}
				declared := object(object(object(config["flows"])[flow])["scopes"])
				for _, scope := range array(required) {
					name := stringValue(scope)
					desc, ok := declared[name]
					if ok && name != "" && !found[name] {
						out = append(out, map[string]string{"name": name, "description": stringValue(desc)})
						found[name] = true
					}
				}
			}
		}
	}
	return out
}

func (g Gateways) ImportSpec(ctx context.Context, org string, d data.Spec, raw []byte) (map[string]any, error) {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, data.ErrRequest
	}
	info := object(doc["info"])
	d.Title, d.Version, d.Description, d.Summary = stringValue(info["title"]), stringValue(info["version"]), stringValue(info["description"]), stringValue(info["summary"])
	if d.Title == "" || d.Version == "" || stringValue(doc["openapi"]) == "" || d.Subsystem == "" {
		return nil, data.ErrRequest
	}
	title := strings.Join(strings.Fields(titlePunctuation.ReplaceAllString(strings.ToUpper(d.Title), "")), "-")
	d.Suffix = serviceEnding.ReplaceAllString(title, "") + ".v" + strings.Split(d.Version, ".")[0]
	d.SpecVersion = "openapi=" + stringValue(doc["openapi"])
	validated, err := data.ValidateSpec(ctx, raw, stringValue(info["x-csbc-api-standard"]))
	if err != nil {
		return nil, err
	}
	info["x-csbc-api-standard"] = validated.Version
	info["x-csbc-api-standard-ruleset"] = validated.Ruleset
	b, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	d.Raw = string(b)
	d.Operations, err = json.Marshal(operations(doc))
	if err != nil {
		return nil, err
	}
	return g.Store.SaveSpec(ctx, org, d)
}
func DecodeSpec(raw string) (map[string]any, error) {
	var doc map[string]any
	err := yaml.Unmarshal([]byte(raw), &doc)
	return doc, err
}

// CatalogScopes groups each scope once and preserves the service's operation
// order. Old documents can contain plain strings instead of structured scopes.
func CatalogScopes(services []map[string]any) []map[string]any {
	out := []map[string]any{}
	groups := map[string]map[string]any{}
	for _, service := range services {
		byName := map[string]map[string]any{}
		for _, op := range array(service["operations"]) {
			for _, raw := range array(object(op)["scopes"]) {
				scope := object(raw)
				name := stringValue(scope["name"])
				parts := strings.Split(name, ":")
				if len(parts) < 3 {
					continue
				}
				group := groups[name]
				if group == nil {
					group = map[string]any{"name": name, "description": scope["description"], "namespace": parts[0], "resourceType": parts[1], "action": parts[len(parts)-1], "services": []any{}}
					if len(parts) > 3 {
						group["subResourceTypes"] = parts[2 : len(parts)-1]
					}
					groups[name] = group
					out = append(out, group)
				}
				entry := byName[name]
				if entry == nil {
					entry = map[string]any{"operationIds": []string{}}
					for _, key := range []string{"name", "environment", "version", "specVersion", "subsystem"} {
						if v, ok := service[key]; ok {
							entry[key] = v
						}
					}
					byName[name] = entry
					group["services"] = append(array(group["services"]), entry)
				}
				ids := entry["operationIds"].([]string)
				id := stringValue(object(op)["operationId"])
				if id != "" && !slices.Contains(ids, id) {
					entry["operationIds"] = append(ids, id)
				}
			}
		}
	}
	return out
}
