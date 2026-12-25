package controllers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) organizationGateways(w http.ResponseWriter, r *http.Request) {
	ctx, token, org := r.Context(), subjectToken(r), r.PathValue("org")
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	if r.Method == "DELETE" {
		changed, err := s.Gateways.Unassign(ctx, token, org, r.PathValue("unit"), r.PathValue("gateway"))
		if err != nil {
			gatewayError(w, err)
			return
		}
		status := "no-update-namespace-not-assigned"
		if changed {
			status = "namespace-unassigned"
		}
		write(w, 200, map[string]string{"result": status})
		return
	}
	pat, err := s.Gateways.OrganizationToken(ctx, token, org, "Namespace.Assign")
	if err != nil {
		gatewayError(w, err)
		return
	}
	rows, err := s.Gateways.KC.Assignments(ctx, pat, org)
	if err != nil {
		gatewayError(w, err)
		return
	}
	if !strings.HasSuffix(r.Pattern, "/activity") {
		write(w, 200, rows)
		return
	}
	f := data.ActivityFilter{First: 20}
	for key, dest := range map[string]*int{"first": &f.First, "skip": &f.Skip} {
		if value := r.URL.Query().Get(key); value != "" {
			*dest, err = strconv.Atoi(value)
			if err != nil || *dest < 0 {
				validation(w, key, "Invalid pagination")
				return
			}
		}
	}
	f.First = min(f.First, 100)
	names := make([]string, 0, len(rows))
	for _, item := range rows {
		names = append(names, item.Name)
	}
	events, err := s.Directory.OrganizationActivities(ctx, names, f)
	if err != nil {
		gatewayError(w, err)
		return
	}
	for _, row := range events {
		delete(row, "id")
		if row["blob"] == nil {
			delete(row, "blob")
		}
	}
	write(w, 200, events)
}

func (s Server) organizationAccess(w http.ResponseWriter, r *http.Request) {
	ctx, token, org := r.Context(), subjectToken(r), r.PathValue("org")
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	pat, err := s.Gateways.OrganizationToken(ctx, token, org, "GroupAccess.Manage")
	if err != nil {
		gatewayError(w, err)
		return
	}
	if r.Method == "PUT" {
		var desired data.OrganizationAccess
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&desired) != nil || desired.Members == nil {
			validation(w, "body", "Invalid organization membership")
			return
		}
		if err = s.Gateways.UpdateMembers(ctx, pat, org, desired); err != nil {
			gatewayError(w, err)
			return
		}
		w.WriteHeader(204)
		return
	}
	access, err := s.Gateways.KC.OrganizationAccess(ctx, pat, org)
	if err != nil {
		gatewayError(w, err)
		return
	}
	if strings.HasSuffix(r.Pattern, "/roles") {
		roles, err := business.OrganizationRoles(access)
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, roles)
		return
	}
	write(w, 200, access)
}

type batchResult struct {
	Status   int    `json:"status"`
	Result   string `json:"result"`
	ID       string `json:"id"`
	Children []any  `json:"childResults"`
}

func writeBatch(w http.ResponseWriter, id string, created bool) {
	action := "updated"
	if created {
		action = "created"
	}
	write(w, 200, batchResult{200, action, id, []any{}})
}
func (s Server) organizationRecords(w http.ResponseWriter, r *http.Request) {
	ctx, token, org, name := r.Context(), subjectToken(r), r.PathValue("org"), r.PathValue("name")
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	if strings.HasSuffix(r.Pattern, "/{org}") {
		var record data.OrgRecord
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&record) != nil {
			validation(w, "body", "Invalid organization")
			return
		}
		id, fresh, err := s.Gateways.SaveOrganization(ctx, token, org, record)
		if err != nil {
			gatewayError(w, err)
			return
		}
		writeBatch(w, id, fresh)
		return
	}
	if _, err := s.Gateways.OrganizationToken(ctx, token, org, "Dataset.Manage"); err != nil {
		gatewayError(w, err)
		return
	}
	switch r.Method {
	case "PUT":
		raw, err := readRecord(w, r)
		var d struct {
			Name, Title, Organization, OrganizationUnit string
			Tags                                        []string
			Contacts, Resources                         []map[string]any
		}
		if err != nil || json.Unmarshal(raw, &d) != nil || d.Name == "" || d.Title == "" || d.Organization != org || d.OrganizationUnit == "" {
			validation(w, "body", "Invalid dataset or organization")
			return
		}
		id, fresh, err := s.Directory.WriteDraft(ctx, "org/"+org, raw)
		if err != nil {
			validation(w, "body", "Unable to apply dataset")
			return
		}
		writeBatch(w, id, fresh)
	case "DELETE":
		id, err := s.Directory.RemoveOrgDraft(ctx, org, name)
		if err != nil {
			validation(w, "name", "Dataset not found or in use")
			return
		}
		write(w, 200, batchResult{200, "deleted", id, []any{}})
	default:
		rows, err := s.Directory.OrgDatasets(ctx, org, name)
		if err != nil {
			gatewayError(w, err)
			return
		}
		if name == "" {
			write(w, 200, rows)
		} else if len(rows) == 0 {
			w.WriteHeader(204)
		} else {
			write(w, 200, rows[0])
		}
	}
}
