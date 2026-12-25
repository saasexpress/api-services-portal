package controllers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) application(w http.ResponseWriter, r *http.Request, op string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok {
		gatewayError(w, business.Forbidden)
		return
	}
	var id string
	var input data.ApplicationInput
	if op != "createApplication" && (json.Unmarshal(v["id"], &id) != nil || id == "") {
		validation(w, "id", "Invalid identifier")
		return
	}
	switch op {
	case "createApplication":
		if json.Unmarshal(v["name"], &input.Name) != nil || v["description"] != nil && json.Unmarshal(v["description"], &input.Description) != nil {
			validation(w, "name", "Invalid application")
			return
		}
	case "updateApplication":
		var fields map[string]json.RawMessage
		if json.Unmarshal(v["data"], &fields) != nil || json.Unmarshal(v["data"], &input) != nil {
			validation(w, "data", "Invalid application")
			return
		}
		for key := range fields {
			if key != "name" && key != "description" {
				unavailable(w, r)
				return
			}
		}
		if fields["description"] == nil || fields["name"] == nil {
			unavailable(w, r)
			return
		}
	}
	result, err := s.Gateways.Application(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token"), op, id, input)
	if errors.Is(err, pgx.ErrNoRows) {
		unavailable(w, r)
		return
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}
