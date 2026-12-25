package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) connectionRoutes(mux *http.ServeMux) {
	const path = "/ds/api/sdx/v1/organizations/{org}/connections"
	mux.HandleFunc("GET "+path, s.connections)
	mux.HandleFunc("PUT "+path, s.connections)
	mux.HandleFunc("PUT "+path+"/approval", s.connections)
	mux.HandleFunc("POST "+path+"/{id}/lifecycle", s.connections)
	mux.HandleFunc("DELETE "+path+"/{id}", s.connections)
}
func (s Server) connections(w http.ResponseWriter, r *http.Request) {
	ctx, org, token := r.Context(), r.PathValue("org"), subjectToken(r)
	_, err := s.Gateways.OrganizationToken(ctx, token, org, "System.Manage")
	if err != nil {
		gatewayError(w, err)
		return
	}
	var out any
	switch r.Method {
	case "PUT":
		var in data.Connection
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
			validation(w, "body", "Invalid connection")
			return
		}
		if s.Auth == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		// Partner onboarding uses a signed client-credentials token. Restrict
		// this exception to R1 submissions after the organization UMA check.
		var user data.Identity
		if in.PolicyVersion == "SDX.R1.00" && !strings.HasSuffix(r.Pattern, "/approval") {
			verifier := *s.Auth
			verifier.Client = os.Getenv("SDX_PROVISIONER_CLIENT_ID")
			user, err = verifier.Verify(ctx, token)
		} else {
			user, err = s.apiUser(r)
		}
		if err != nil {
			gatewayError(w, business.Forbidden)
			return
		}
		in.Caller = user
		out, err = s.Gateways.Connection(ctx, org, token, in, strings.HasSuffix(r.Pattern, "/approval"))
	case "POST":
		var in struct{ Action string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || in.Action == "revoke" {
			validation(w, "action", "Invalid lifecycle action")
			return
		}
		out, err = s.Directory.Lifecycle(ctx, org, r.PathValue("id"), in.Action)
	case "DELETE":
		if r.URL.Query().Get("action") == "revoke" {
			out, err = s.Directory.Lifecycle(ctx, org, r.PathValue("id"), "revoke")
			break
		}
		err = s.Directory.DeleteConnection(ctx, org, r.PathValue("id"))
		out = map[string]string{"result": "deleted"}
	default:
		out, err = s.Directory.Connections(ctx, org)
	}
	switch {
	case errors.Is(err, data.ErrClientOrg), errors.Is(err, data.ErrConnection):
		validation(w, "clientId", err.Error())
	case errors.Is(err, data.ErrUnrelated):
		validation(w, "organization", err.Error())
	case errors.Is(err, data.ErrPending):
		validation(w, "isApproved", err.Error())
	case errors.Is(err, data.ErrRequest):
		validation(w, "action", "Invalid lifecycle action")
	case errors.Is(err, data.ErrDependencies):
		validation(w, "isActive", "Cannot revoke this connection until its access configuration has been removed")
	case errors.Is(err, data.ErrFlow):
		unavailable(w, r)
	case errors.Is(err, pgx.ErrNoRows):
		write(w, 500, map[string]string{"message": "Internal Server Error"})
	case errors.Is(err, business.InvalidClient), errors.Is(err, business.MissingClient), errors.Is(err, business.MissingService):
		write(w, 422, map[string]string{"message": err.Error()})
	case err != nil:
		gatewayError(w, err)
	default:
		write(w, 200, out)
	}
}
