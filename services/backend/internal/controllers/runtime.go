package controllers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) runtimeRoutes(mux *http.ServeMux) {
	const rg = "/ds/api/sdx/v1/organizations/{org}/runtime-groups"
	mux.HandleFunc("PUT "+rg, s.runtimeGroups)
	mux.HandleFunc("GET "+rg, s.runtimeGroups)
	mux.HandleFunc("DELETE "+rg+"/{name}/environments/{env}", s.runtimeGroups)
	mux.HandleFunc("POST "+rg+"/{name}/environments/{env}/tokens", s.runtimeGroups)
}
func (s Server) runtimeGroups(w http.ResponseWriter, r *http.Request) {
	ctx, org, name, env := r.Context(), r.PathValue("org"), r.PathValue("name"), r.PathValue("env")
	_, err := s.Gateways.OrganizationToken(ctx, subjectToken(r), org, "System.Manage")
	if err != nil {
		gatewayError(w, err)
		return
	}
	var out any
	switch r.Method {
	case "PUT":
		var in data.RuntimeGroup
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || in.Name == "" {
			validation(w, "body.name", "'name' is required")
			return
		}
		var id string
		var fresh bool
		id, fresh, err = s.Gateways.SaveRuntime(ctx, org, in)
		if err == nil {
			writeBatch(w, id, fresh)
			return
		}
	case "DELETE":
		_, err = s.Directory.RuntimeEndpoint(ctx, org, name, env, true)
		out = map[string]string{"result": "deleted"}
	case "POST":
		var tok string
		tok, err = s.Gateways.RuntimeToken(ctx, org, name, env)
		w.Header().Set("Cache-Control", "no-store")
		out = map[string]string{"token": tok}
	default:
		out, err = s.Directory.RuntimeGroups(ctx, org, r.URL.Query().Get("filter") == "available")
	}
	switch {
	case errors.Is(err, business.BadRuntimeName):
		write(w, 400, map[string]string{"result": "create-failed", "reason": err.Error()})
	case errors.Is(err, business.BadEndpoint):
		write(w, 422, map[string]string{"message": err.Error()})
	case errors.Is(err, pgx.ErrNoRows):
		validation(w, "environment", "Runtime Group not found for the specified environment")
	case errors.Is(err, data.ErrDependencies):
		write(w, 409, map[string]string{"code": "conflict", "message": "Runtime group endpoint is in use"})
	case errors.Is(err, data.ErrRequest):
		validation(w, "body", "Invalid runtime group")
	case err != nil:
		gatewayError(w, err)
	default:
		write(w, 200, out)
	}
}
