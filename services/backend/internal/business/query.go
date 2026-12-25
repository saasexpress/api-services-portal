package business

import (
	"encoding/json"
	"slices"
)

type Session struct {
	Anonymous   bool
	Maintenance bool
	User        struct{ Roles []string }
}

type Query struct {
	ID, Root, Value string
	Limit           *int32
}

func Resolve(id, operation string, variables map[string]json.RawMessage) (Query, bool) {
	spec, ok := map[string][3]string{
		"1e1ba6": {"ListOrganizations", "allOrganizations", ""},
		"eb765e": {"GET", "allOrganizations", ""},
		"baaf73": {"ListOrganizationUnits", "allOrganizations", "org"},
		"1af923": {"GetAllLegals", "allLegals", ""},
		"45c0fc": {"GET", "allDatasets", "search"},
		"a7ee78": {"GetAllDatasets", "allDatasets", "search"},
		"fbb712": {"GET", "allDatasets", "search"},
	}[id]
	if !ok || operation != "" && spec[0] != operation {
		return Query{}, false
	}
	q := Query{ID: id, Root: spec[1]}
	if key := spec[2]; key != "" {
		var v *string
		if json.Unmarshal(variables[key], &v) != nil || v == nil {
			return Query{}, false
		}
		q.Value = *v
	}
	if raw, exists := variables["first"]; exists && (id == "a7ee78" || id == "fbb712") {
		if json.Unmarshal(raw, &q.Limit) != nil || q.Limit != nil && *q.Limit <= 0 {
			return Query{}, false
		}
	}
	return q, true
}

func (q Query) Allowed(s Session) bool {
	if s.Anonymous || s.Maintenance {
		return false
	}
	return slices.Contains(s.User.Roles, "api-owner") || slices.Contains(s.User.Roles, "portal-user") && (q.Root == "allDatasets" || slices.Contains(s.User.Roles, "provider-user"))
}
