package controllers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) consumerReport(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("gateway")
	if err := s.Gateways.CanReadAccess(r.Context(), data.Identity{Namespace: &ns}, subjectToken(r)); err != nil {
		gatewayError(w, err)
		return
	}
	rows, err := s.Directory.ConsumerReport(r.Context(), ns, strings.HasSuffix(r.Pattern, "/consumer-requests"))
	if err != nil {
		failed(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, 200, rows)
}

func (s Server) gatewayPattern(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("gateway")
	token := subjectToken(r)
	if token == "" || strings.ContainsAny(ns, "/#") {
		gatewayError(w, business.Forbidden)
		return
	}
	perms, err := s.Gateways.KC.Access(r.Context(), token, ns+"#GatewayConfig.Publish")
	if err != nil {
		gatewayError(w, err)
		return
	}
	if !slices.ContainsFunc(perms, func(p data.Permission) bool {
		return p.Name == ns && slices.Contains(p.Scopes, "GatewayConfig.Publish")
	}) {
		gatewayError(w, business.Forbidden)
		return
	}
	var in struct {
		Pattern    string
		Parameters map[string]string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || in.Pattern != "simple-service.r1" {
		validation(w, "inputs.pattern", "unsupported pattern")
		return
	}
	for _, field := range []string{"service_name", "service_url"} {
		if in.Parameters[field] == "" {
			validation(w, "inputs."+field, "missing required parameter")
			return
		}
	}
	service := in.Parameters["service_name"]
	name, tags := "sdx."+service, []string{"ns." + ns + "." + service}
	route := map[string]any{"name": name, "tags": tags, "hosts": []string{service + ".dev.api.gov.bc.ca"}}
	write(w, 200, map[string]any{"documents": []any{map[string]any{"kind": "GatewayService", "name": name, "tags": tags, "url": in.Parameters["service_url"], "routes": []any{route}}}})
}
