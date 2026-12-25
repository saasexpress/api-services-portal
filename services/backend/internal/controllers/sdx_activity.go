package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"gopkg.in/yaml.v3"
	"net/http"
	"strconv"
	"strings"
)

func (s Server) sdxActivity(w http.ResponseWriter, r *http.Request) {
	ctx, org := r.Context(), r.PathValue("org")
	public := org == ""
	if public {
		org = r.URL.Query().Get("organization")
	} else if _, err := s.Gateways.OrganizationToken(ctx, subjectToken(r), org, "System.Manage"); err != nil {
		gatewayError(w, err)
		return
	}
	first, skip := 20, 0
	for key, dest := range map[string]*int{"first": &first, "skip": &skip} {
		if value := r.URL.Query().Get(key); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				validation(w, key, "Expected non-negative integer")
				return
			}
			*dest = n
		}
	}
	if r.Pattern == "GET /ds/api/sdx/v1/activity" {
		if s.Auth == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		user, err := s.Auth.Verify(ctx, subjectToken(r))
		if err != nil || strings.TrimSpace(user.Email) == "" {
			gatewayError(w, business.Forbidden)
			return
		}
		if r.URL.Query().Get("filter") != "me" {
			validation(w, "filter", "Expected me")
			return
		}
		items, err := s.Directory.PersonalActivity(ctx, user.Email, min(first, 100), skip, r.URL.Query().Get("sortBy") == "createdAtAsc")
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, items)
		return
	}
	items, err := s.Directory.SDXActivity(ctx, org, public, min(first, 100), skip)
	if err != nil {
		failed(w)
		return
	}
	write(w, 200, items)
}

func (s Server) orgKeys(w http.ResponseWriter, r *http.Request) {
	org, ctx, token := r.PathValue("org"), r.Context(), subjectToken(r)
	if _, err := s.Gateways.OrganizationToken(ctx, token, org, "System.Manage"); err != nil {
		gatewayError(w, err)
		return
	}
	if s.Auth == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	u, err := s.Auth.Verify(ctx, token)
	if err != nil {
		gatewayError(w, business.Forbidden)
		return
	}
	var input struct{ RuntimeGroupName, Environment string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || input.RuntimeGroupName == "" || input.Environment == "" {
		validation(w, "body", "Runtime group and environment required")
		return
	}
	groups, err := s.Gateways.EdgeRuntimes(ctx, org, input.RuntimeGroupName, true)
	found := false
	for _, group := range groups {
		if group["environment"] == input.Environment {
			found = true
		}
	}
	if errors.Is(err, business.RuntimeMissing) || !found {
		write(w, 400, map[string]string{"code": "misconfig_error", "message": fmt.Sprintf("[400] Runtime Group %s not found", input.RuntimeGroupName)})
		return
	}
	result, err := data.RequestCSR(ctx, org, input.RuntimeGroupName, input.Environment, u)
	if err != nil {
		gatewayError(w, err)
		return
	}
	b, err := yaml.Marshal(result)
	if err != nil {
		failed(w)
		return
	}
	if err = s.Directory.SDXEvent(ctx, org, "OrganizationCertificate", "requested", map[string]any{"runtimeGroupName": input.RuntimeGroupName}, nil); err != nil {
		failed(w)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
