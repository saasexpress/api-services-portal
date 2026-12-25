package controllers

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) specRoutes(mux *http.ServeMux) {
	const base = "/ds/api/sdx/v1/"
	for _, path := range []string{"organizations/{org}/oas-services", "catalog/services"} {
		for _, suffix := range []string{"", "/{name}", "/{name}/oas-spec"} {
			mux.HandleFunc("GET "+base+path+suffix, s.specs)
		}
	}
	mux.HandleFunc("PUT "+base+"organizations/{org}/oas-services", s.specs)
	mux.HandleFunc("DELETE "+base+"organizations/{org}/oas-services/{name}", s.specs)
}
func (s Server) specs(w http.ResponseWriter, r *http.Request) {
	ctx, org, name := r.Context(), r.PathValue("org"), r.PathValue("name")
	if org != "" {
		if _, err := s.Gateways.OrganizationToken(ctx, subjectToken(r), org, "System.Manage"); err != nil {
			gatewayError(w, err)
			return
		}
	}
	switch r.Method {
	case "PUT":
		q := r.URL.Query()
		env := q.Get("environment")
		valid := strings.Split(os.Getenv("SDX_ENVIRONMENTS"), ",")
		if env == "" || !slices.Contains(valid, env) {
			validation(w, "environment", fmt.Sprintf("Environment '%s' is not a valid SDX environment. Valid environments: %s", env, strings.Join(valid, ", ")))
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil || len(raw) == 0 {
			validation(w, "body", "No body content found in request")
			return
		}
		result, err := s.Gateways.ImportSpec(ctx, org, data.Spec{Environment: env, Subsystem: q.Get("subsystem"), Upstream: q.Get("upstreamUrl")}, raw)
		if errors.Is(err, data.ErrRequest) || errors.Is(err, pgx.ErrNoRows) {
			validation(w, "spec", "Invalid OpenAPI specification or subsystem")
			return
		}
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, result)
	case "DELETE":
		err := s.Directory.DeleteSpec(ctx, org, name)
		if errors.Is(err, data.ErrDependencies) {
			write(w, 422, map[string]string{"message": "OAS service cannot be deleted because it has active connection requests"})
			return
		}
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]string{"result": "deleted", "refKey": name})
	default:
		rows, err := s.Directory.Specs(ctx, org, name)
		if err != nil {
			failed(w)
			return
		}
		if name == "" {
			write(w, 200, rows)
			return
		}
		if len(rows) != 1 {
			write(w, 422, map[string]string{"message": "Service not found"})
			return
		}
		raw, _ := rows[0]["spec"].(string)
		delete(rows[0], "spec")
		if strings.HasSuffix(r.Pattern, "/oas-spec") {
			doc, err := business.DecodeSpec(raw)
			if err != nil {
				failed(w)
				return
			}
			write(w, 200, doc)
			return
		}
		write(w, 200, rows[0])
	}
}
