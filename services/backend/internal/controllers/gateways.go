package controllers

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func gatewayError(w http.ResponseWriter, err error) {
	if _, ok := w.(graphqlWriter); ok && (errors.Is(err, business.Forbidden) || errors.Is(err, business.Occupied)) {
		message := "Missing required permission"
		if errors.Is(err, business.Occupied) {
			message = "Resource already exists. Use edit access to change existing permissions."
		}
		write(w, 200, map[string]any{"data": nil, "errors": []map[string]string{{"message": message}}})
		return
	}
	switch {
	case errors.Is(err, business.GatewayInUse):
		if _, graphql := w.(graphqlWriter); graphql {
			write(w, 200, map[string]any{"data": nil, "errors": []map[string]string{{"message": err.Error()}}})
			return
		}
		write(w, 422, map[string]any{"code": "validation_error", "message": "Unable to delete gateway", "fields": map[string]any{"d0": map[string]string{"message": err.Error()}}})
	case errors.Is(err, business.Forbidden):
		write(w, 403, map[string]string{"message": "Missing required permission"})
	case errors.Is(err, business.Occupied):
		validation(w, "d0", "Namespace already exists")
	case errors.Is(err, business.InvalidGateway):
		validation(w, "d0", "Invalid gateway name or display name")
	case errors.Is(err, business.Unsupported):
		write(w, 501, map[string]string{"error": "not_implemented"})
	default:
		log.Print("gateway operation: ", err)
		write(w, 502, map[string]string{"error": "gateway_operation_failed"})
	}
}

func (s Server) gateway(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		unavailable(w, r)
		return
	}
	token := subjectToken(r)
	verify := s.Auth.Verify
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		verify = s.Auth.VerifyGatewayBearer
	}
	user, err := verify(r.Context(), token)
	if err != nil {
		write(w, 401, map[string]string{"code": "invalid_token"})
		return
	}
	v2 := !strings.HasPrefix(r.URL.Path, "/ds/api/v3/")
	if r.Method == "GET" || r.Method == "HEAD" {
		rows, err := s.Gateways.List(r.Context(), token)
		if err != nil {
			gatewayError(w, err)
			return
		}
		if v2 {
			names := []string{}
			for _, row := range rows {
				names = append(names, row["name"].(string))
			}
			sort.Strings(names)
			write(w, 200, names)
			return
		}
		items := []map[string]string{}
		for _, row := range rows {
			items = append(items, map[string]string{"gatewayId": row["name"].(string), "displayName": row["displayName"].(string)})
		}
		sort.Slice(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if a["displayName"] == b["displayName"] {
				return a["gatewayId"] < b["gatewayId"]
			}
			return a["displayName"] < b["displayName"]
		})
		write(w, 200, items)
		return
	}
	if r.Method == "DELETE" {
		force := r.URL.Query().Get("force")
		if force != "" && force != "true" && force != "false" {
			validation(w, "force", "Expected boolean")
			return
		}
		if err = s.Gateways.DeleteGateway(r.Context(), user, token, r.PathValue("gateway"), force == "true"); err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, true)
		return
	}
	var input struct{ Name, GatewayID, DisplayName string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil {
		validation(w, "body", "Invalid gateway")
		return
	}
	if v2 {
		input.GatewayID = input.Name
		if message := business.GatewayValidation(input.Name, input.DisplayName); message != "" {
			write(w, 422, map[string]any{"code": "validation_error", "message": "Unable to create gateway", "fields": map[string]any{"d0": map[string]string{"message": message}}})
			return
		}
	}
	if !v2 {
		if message := business.GatewayValidation(input.GatewayID, input.DisplayName); message != "" {
			write(w, 422, struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Fields  any    `json:"fields"`
			}{"validation_error", "Unable to create Gateway", map[string]any{"d0": map[string]string{"message": message}}})
			return
		}
	}
	resource, err := s.Gateways.Create(r.Context(), user, input.GatewayID, input.DisplayName)
	if err != nil {
		gatewayError(w, err)
		return
	}
	if v2 {
		write(w, 200, map[string]string{"name": resource.Name, "displayName": resource.DisplayName})
		return
	}
	write(w, 200, struct {
		GatewayID   string `json:"gatewayId"`
		DisplayName string `json:"displayName"`
	}{resource.Name, resource.DisplayName})
}

func (s Server) namespaces(w http.ResponseWriter, r *http.Request, id string) {
	if _, ok := s.user(r); !ok {
		write(w, 403, map[string]string{"error": "access_denied"})
		return
	}
	list, err := s.Gateways.List(r.Context(), r.Header.Get("X-Forwarded-Access-Token"))
	if err != nil {
		gatewayError(w, err)
		return
	}
	for i, row := range list {
		if id == "afc05a" {
			list[i] = map[string]any{"name": row["name"]}
		}
		if id == "51c470" {
			list[i] = map[string]any{"name": row["name"], "id": row["id"]}
		}
	}
	write(w, 200, map[string]any{"data": map[string]any{"allNamespaces": list}})
}

func (s Server) switchGateway(w http.ResponseWriter, r *http.Request) {
	u, key := s.session(r)
	if key == "" {
		write(w, 401, map[string]string{"error": "invalid_session"})
		return
	}
	err := s.Gateways.Switch(r.Context(), key, r.Header.Get("X-Forwarded-Access-Token"), r.PathValue("gateway"), u)
	if err != nil {
		write(w, 400, map[string]any{"switch": false, "error": "ns_assign_fail"})
		return
	}
	write(w, 200, map[string]bool{"switch": true})
}

func (s Server) assign(w http.ResponseWriter, r *http.Request) {
	token := subjectToken(r)
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	enable := r.URL.Query().Get("enable")
	if enable != "" && enable != "true" && enable != "false" {
		validation(w, "enable", "Expected boolean")
		return
	}
	changed, err := s.Gateways.Assign(r.Context(), token, r.PathValue("gateway"), r.PathValue("org"), r.PathValue("unit"), enable != "false")
	if err != nil {
		gatewayError(w, err)
		return
	}
	result := "namespace-assigned"
	if !changed {
		result = "no-update-namespace-already-assigned"
	}
	write(w, 200, map[string]string{"result": result})
}

func (s Server) gatewayRecord(w http.ResponseWriter, r *http.Request) {
	ctx, ns, token := r.Context(), r.PathValue("gateway"), subjectToken(r)
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	var result any
	var err error
	if strings.HasSuffix(r.Pattern, "{gateway}") {
		result, err = s.Gateways.Profile(ctx, token, ns, os.Getenv("GWA_PROD_ENV_SLUG"))
	} else if err = s.Gateways.Manage(ctx, token, ns); err == nil {
		switch {
		case r.Method == "DELETE":
			var id string
			id, err = s.Directory.DeleteInactive(ctx, ns, r.PathValue("appId"), strings.Contains(r.Pattern, "/products/"))
			result = map[string]any{"id": id, "status": 200, "result": "deleted", "childResults": []any{}}
		case strings.HasSuffix(r.Pattern, "/links"):
			result, err = s.Gateways.Links(ctx, ns)
		default:
			result, err = s.Directory.Draft(ctx, ns, r.PathValue("name"))
			if errors.Is(err, pgx.ErrNoRows) {
				pat, e := s.Gateways.KC.Login(ctx)
				if e != nil {
					gatewayError(w, e)
					return
				}
				group, e := s.Gateways.KC.Group(ctx, pat, ns)
				if e != nil {
					gatewayError(w, e)
					return
				}
				if org := group.Value("org"); org != "" && group.Value("org-enabled") == "true" {
					drafts, e := s.Directory.OrgDatasets(ctx, org, r.PathValue("name"))
					if e != nil {
						gatewayError(w, e)
						return
					}
					if len(drafts) == 1 {
						var record struct{ OrganizationUnit struct{ Name string } }
						if json.Unmarshal(drafts[0], &record) == nil && record.OrganizationUnit.Name != "" && record.OrganizationUnit.Name == group.Value("org-unit") {
							result, err = drafts[0], nil
						}
					}
				}
			}
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		validation(w, "record", "Record unavailable or still in use")
		return
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, result)
}

func (s Server) changeGateway(w http.ResponseWriter, r *http.Request, id string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok {
		gatewayError(w, business.Forbidden)
		return
	}
	token := r.Header.Get("X-Forwarded-Access-Token")
	var err error
	var field string
	var result any = true
	switch id {
	case "0dc9ad":
		if u.Namespace == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		field = "markNamespaceNotificationViewed"
		err = s.Gateways.MarkNotice(r.Context(), token, *u.Namespace)
	case "5918f7", "85071c":
		var name string
		if json.Unmarshal(v["name"], &name) != nil || name == "" {
			gatewayError(w, business.InvalidGateway)
			return
		}
		resource, e := s.Gateways.Create(r.Context(), u, name, "")
		if e != nil {
			gatewayError(w, e)
			return
		}
		field = "createNamespace"
		result = map[string]string{"name": resource.Name, "id": resource.ID}
	case "d7f179", "c826ea":
		var name string
		var force *bool
		if json.Unmarshal(v["name"], &name) != nil || (id == "c826ea" && (json.Unmarshal(v["force"], &force) != nil || force == nil)) {
			validation(w, "variables", "Invalid gateway parameters")
			return
		}
		field = "forceDeleteNamespace"

		err = s.Gateways.DeleteGateway(r.Context(), u, token, name, force != nil && *force)
	case "093a62":
		// This document has no arguments. Ignore any extraneous variables.
		// There is no assignment to make without an organization and unit.
		field, result = "updateCurrentNamespace", nil
		if u.Namespace != nil {
			err = business.InvalidGateway
		}
	case "a5ae8c", "42a853":
		if u.Namespace == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		if id == "a5ae8c" {
			var display string
			if json.Unmarshal(v["displayName"], &display) != nil {
				gatewayError(w, business.InvalidGateway)
				return
			}
			field = "updateCurrentNamespaceDisplayName"
			result = "true"
			err = s.Gateways.Rename(r.Context(), token, *u.Namespace, display)
		} else {
			var org, unit string
			if json.Unmarshal(v["org"], &org) != nil || json.Unmarshal(v["orgUnit"], &unit) != nil {
				gatewayError(w, business.InvalidGateway)
				return
			}
			field = "updateCurrentNamespace"
			result = nil
			err = s.Gateways.RequestAssignment(r.Context(), token, *u.Namespace, org, unit)
		}
	default:
		unavailable(w, r)
		return
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{field: result}})
}
