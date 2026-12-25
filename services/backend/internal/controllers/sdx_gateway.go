package controllers

import (
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/http"
	"slices"
	"strings"
)

func (s Server) edgeRoutes(mux *http.ServeMux) {
	const root = "/ds/api/sdx/v1/organizations/{org}/"
	for _, route := range []string{"PUT gateway", "PUT runtime-groups/{runtime}/gateway", "PUT subsystems/{subsystem}/gateway", "GET clients", "GET clients/{subsystem}", "GET subsystems/{subsystem}/access", "PUT subsystems/{subsystem}/access", "PUT patterns/{pattern}"} {
		method, path, _ := strings.Cut(route, " ")
		mux.HandleFunc(method+" "+root+path, s.edge)
	}
}
func (s Server) edge(w http.ResponseWriter, r *http.Request) {
	ctx, token, org, sub := r.Context(), subjectToken(r), r.PathValue("org"), r.PathValue("subsystem")
	pat, err := s.Gateways.OrganizationToken(ctx, token, org, "System.Manage")
	if err != nil {
		gatewayError(w, err)
		return
	}
	var out any
	switch {
	case strings.HasSuffix(r.Pattern, "/gateway"):
		if s.Auth == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		user, e := s.Auth.Verify(ctx, token)
		if e != nil {
			gatewayError(w, business.Forbidden)
			return
		}
		runtime := r.PathValue("runtime")
		if sub != "" {
			var input struct{ RuntimeGroupName string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || input.RuntimeGroupName == "" {
				validation(w, "runtimeGroupName", "Runtime Group required")
				return
			}
			runtime = input.RuntimeGroupName
		}
		var id string
		id, err = s.Gateways.RegisterEdge(ctx, pat, user.Sub, org, runtime, sub)
		out = map[string]string{"gatewayId": id}
	case strings.HasSuffix(r.Pattern, "/access"):
		var record map[string]any
		record, err = s.Gateways.EdgeClient(ctx, org, sub)
		if err != nil {
			break
		}
		var current data.OrganizationAccess
		current, err = s.Gateways.KC.SubsystemAccess(ctx, pat, record["clientId"].(string))
		if err != nil {
			break
		}
		if r.Method == "PUT" {
			var desired data.OrganizationAccess
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&desired) != nil || desired.Members == nil {
				validation(w, "members", "Expected members")
				return
			}
			desired.Name, desired.Parent = current.Name, current.Parent
			err = s.Gateways.KC.SyncMembers(ctx, pat, current, desired)
			if err == nil {
				w.WriteHeader(204)
				return
			}
		} else {
			members := []map[string]any{}
			for _, m := range current.Members {
				members = append(members, map[string]any{"member": map[string]string{"id": m.Member.ID, "name": m.Member.Username, "email": m.Member.Email}, "roles": m.Roles})
			}
			out = map[string]any{"members": members}
		}
	case r.PathValue("pattern") != "":
		pattern, action := r.PathValue("pattern"), r.URL.Query().Get("action")
		if !slices.Contains([]string{"sdx-runtime-group.r1", "sdx-keys.r1", "sdx-subsystem.r1", "sdx-service.r1"}, pattern) || !slices.Contains([]string{"apply", "delete", "diff", "preview"}, action) {
			unavailable(w, r)
			return
		}
		var body struct{ Parameters business.PatternParameters }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body) != nil {
			validation(w, "body", "Invalid pattern parameters")
			return
		}
		out, err = s.Gateways.ApplyPattern(ctx, org, pattern, action, body.Parameters)
	default:
		var items []map[string]any
		items, err = s.Gateways.Clients(ctx, pat, org, sub)
		out = items
		if sub != "" && err == nil {
			if len(items) != 1 {
				err = business.MissingClient
			} else {
				out = items[0]
			}
		}
	}
	switch {
	case errors.Is(err, data.Status(409)):
		write(w, 422, map[string]string{"message": "Namespace already exists"})
	case errors.Is(err, business.MissingClient), errors.Is(err, business.RuntimeMissing):
		write(w, 422, map[string]string{"message": err.Error()})
	case errors.Is(err, data.Status(404)):
		write(w, 422, map[string]any{"message": "Incomplete subsystem setup", "fields": map[string]any{"inputs.service_locator": map[string]string{"message": "missing gateway details"}}})
	case err != nil:
		gatewayError(w, err)
	default:
		write(w, 200, out)
	}
}
