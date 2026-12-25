package controllers

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/http"
)

func (s Server) generate(w http.ResponseWriter, r *http.Request) {
	var in data.IssueInput
	status := 200
	if r.Method == "POST" {
		status = 201
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil {
			validation(w, "body", "Invalid credential request")
			return
		}
	}
	out, err := s.Gateways.Generate(r.Context(), subjectToken(r), r.PathValue("gateway"), r.PathValue("client"), in)
	switch {
	case errors.Is(err, data.ErrDuplicateGrant):
		validation(w, "application", data.ErrDuplicateGrant.Error())
	case errors.Is(err, pgx.ErrNoRows):
		validation(w, "application", "Application or environment not found in gateway")
	case errors.Is(err, data.ErrRequest):
		validation(w, "body", "Invalid credential request")
	case err != nil:
		gatewayError(w, err)
	default:
		w.Header().Set("Cache-Control", "no-store")
		write(w, status, json.RawMessage(out))
	}
}
