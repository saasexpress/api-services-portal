package controllers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) activityAPI(w http.ResponseWriter, r *http.Request) { s.activities(w, r, nil) }
func (s Server) activities(w http.ResponseWriter, r *http.Request, v map[string]json.RawMessage) {
	ns := r.PathValue("gateway")
	rest := ns != ""
	f := data.ActivityFilter{First: 20}
	if !rest {
		u, ok := s.user(r)
		if !ok || u.Namespace == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		ns = *u.Namespace
		if v["filter"] != nil && json.Unmarshal(v["filter"], &f) != nil {
			validation(w, "filter", "Invalid activity filter")
			return
		}
	}
	for key, target := range map[string]*int{"first": &f.First, "skip": &f.Skip} {
		var err error
		if rest {
			if value := r.URL.Query().Get(key); value != "" {
				*target, err = strconv.Atoi(value)
			}
		} else if v[key] != nil {
			err = json.Unmarshal(v[key], target)
		}
		if err != nil || *target < 0 {
			validation(w, key, "Invalid pagination")
			return
		}
	}
	f.First = min(f.First, 100)
	if subjectToken(r) == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	if err := s.Gateways.View(r.Context(), subjectToken(r), ns); err != nil {
		gatewayError(w, err)
		return
	}
	rows, err := s.Directory.Activities(r.Context(), ns, f)
	if err != nil {
		gatewayError(w, err)
		return
	}
	if rest {
		for _, row := range rows {
			delete(row, "id")
			if row["blob"] == nil {
				delete(row, "blob")
			}
		}
		write(w, 200, rows)
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{"getFilteredNamespaceActivity": rows}})
}
