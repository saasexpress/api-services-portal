package controllers

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/http"
	"strings"
)

func (s Server) sdxRoutes(mux *http.ServeMux) {
	const root = "/ds/api/sdx/v1/"
	mux.HandleFunc("GET "+root+"activity", s.sdxActivity)
	mux.HandleFunc("GET "+root+"catalog/scopes", func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.Directory.Specs(r.Context(), "", "")
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, business.CatalogScopes(rows))
	})
	mux.HandleFunc("GET "+root+"catalog/activity", s.sdxActivity)
	mux.HandleFunc("GET "+root+"organizations/{org}/activity", s.sdxActivity)
	mux.HandleFunc("POST "+root+"organizations/{org}/keys", s.orgKeys)
	for _, kind := range []string{"organizations", "subsystems"} {
		mux.HandleFunc("GET "+root+"catalog/"+kind, s.sdxCatalog)
		mux.HandleFunc("GET "+root+"catalog/"+kind+"/{name}", s.sdxCatalog)
	}
	const subs = root + "organizations/{org}/subsystems"
	mux.HandleFunc("GET "+subs, s.subsystems)
	mux.HandleFunc("PUT "+subs, s.subsystems)
	mux.HandleFunc("DELETE "+subs+"/{name}", s.subsystems)
}

func (s Server) sdxCatalog(w http.ResponseWriter, r *http.Request) {
	organizations := strings.Contains(r.Pattern, "/catalog/organizations")
	name := r.PathValue("name")
	q := r.URL.Query()
	rows, err := s.Directory.SDXCatalog(r.Context(), "", name, q.Get("integrationClientId"), organizations)
	if err != nil {
		failed(w)
		return
	}
	if name == "" {
		write(w, 200, rows)
		return
	}
	if len(rows) != 1 {
		msg := "Subsystem not found"
		if organizations {
			msg = "Organization not found"
		}
		write(w, 422, map[string]string{"message": msg})
		return
	}
	if q.Get("includeAccess") == "true" {
		if !organizations {
			unavailable(w, r)
			return
		}
		rows[0]["access"], err = s.Gateways.CatalogAccess(r.Context(), subjectToken(r), name)
		if err != nil {
			gatewayError(w, err)
			return
		}
	}
	if organizations && q.Get("includeSubsystems") == "true" {
		rows[0]["subsystems"], err = s.Directory.SDXCatalog(r.Context(), name, "", "", false)
		if err != nil {
			failed(w)
			return
		}
	}
	write(w, 200, rows[0])
}
func (s Server) subsystems(w http.ResponseWriter, r *http.Request) {
	ctx, org := r.Context(), r.PathValue("org")
	pat, err := s.Gateways.OrganizationToken(ctx, subjectToken(r), org, "System.Manage")
	if err != nil {
		gatewayError(w, err)
		return
	}
	if r.Method == "GET" {
		list, err := s.Directory.Subsystems(ctx, org)
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, list)
		return
	}
	in := data.Subsystem{Name: r.PathValue("name")}
	if r.Method == "PUT" && json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		validation(w, "body", "Invalid subsystem")
		return
	}
	out, err := s.Gateways.ChangeSubsystem(ctx, pat, org, in, r.Method == "DELETE")
	switch {
	case errors.Is(err, business.ErrSubsystemName):
		write(w, 400, map[string]string{"result": "create-failed", "reason": err.Error()})
	case errors.Is(err, pgx.ErrNoRows):
		write(w, 422, map[string]string{"message": "Subsystem not found"})
	case errors.Is(err, data.ErrActiveClient), errors.Is(err, data.ErrActiveService), errors.Is(err, data.ErrDependencies):
		write(w, 422, map[string]string{"message": err.Error()})
	case err != nil:
		gatewayError(w, err)
	default:
		write(w, 200, out)
	}
}
