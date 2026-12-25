package controllers

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func (s Server) team(w http.ResponseWriter, r *http.Request, operation string, vars map[string]json.RawMessage) {
	u, valid := s.user(r)
	if !valid {
		gatewayError(w, business.Forbidden)
		return
	}
	var prod, resource string
	var change business.TicketChange
	var ids []string
	env, err := s.Directory.EnvironmentID(r.Context(), os.Getenv("GWA_PROD_ENV_SLUG"))
	if err != nil || json.Unmarshal(vars["prodEnvId"], &prod) != nil || prod != env {
		gatewayError(w, business.Forbidden)
		return
	}
	if operation == "grantPermissions" || operation == "updatePermissions" {
		if json.Unmarshal(vars["data"], &change) != nil {
			validation(w, "data", "Invalid permission request")
			return
		}
		resource = change.ResourceID
	} else if json.Unmarshal(vars["resourceId"], &resource) != nil {
		validation(w, "resourceId", "Missing resource")
		return
	}
	if operation == "revokePermissions" && json.Unmarshal(vars["tickets"], &ids) != nil {
		validation(w, "tickets", "Invalid tickets")
		return
	}
	if operation == "createUmaPolicy" || operation == "updateUmaPolicy" {
		if json.Unmarshal(vars["data"], &change) != nil {
			validation(w, "data", "Invalid client policy")
			return
		}
	}
	if operation == "deleteUmaPolicy" && (json.Unmarshal(vars["policyId"], &change.PolicyID) != nil || change.PolicyID == "") {
		validation(w, "policyId", "Missing policy")
		return
	}
	if operation == "permissionsWithResource" || operation == "permissionsWithOrg" || operation == "permissionsWithScopes" {
		fields := []string{"getPermissionTicketsForResource", "getUmaPoliciesForResource"}
		if operation != "permissionsWithScopes" {
			fields = append(fields, "getOrgPoliciesForResource")
		}
		if operation != "permissionsWithOrg" {
			fields = append(fields, "getResourceSet")
		}
		out := map[string]any{}
		for _, field := range fields {
			value, e := s.Gateways.Team(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token"), resource, field, change, nil)
			if e != nil {
				gatewayError(w, e)
				return
			}
			out[field] = value
		}
		write(w, 200, map[string]any{"data": out})
		return
	}
	result, err := s.Gateways.Team(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token"), resource, operation, change, ids)
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{operation: result}})
}
