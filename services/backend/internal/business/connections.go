package business

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"html"
	"net/url"
	"os"
	"slices"
	"strings"
)

type ConnectionStore interface {
	Lifecycle(context.Context, string, string, string) (data.ConnectionResult, error)
	Connections(context.Context, string) (json.RawMessage, error)
	DeleteConnection(context.Context, string, string) error
	ChangeConnection(context.Context, data.Connection, bool) (data.ConnectionResult, error)
}

var InvalidClient = errors.New("Invalid client id format")
var MissingService = errors.New("Service not found")

func (g Gateways) Connection(ctx context.Context, org, token string, in data.Connection, approve bool) (data.ConnectionResult, error) {
	var empty data.ConnectionResult
	if len(strings.Split(in.ClientID, ".")) != 3 {
		return empty, InvalidClient
	}
	if approve && in.IsApproved == nil || !approve && in.IsApproved != nil && *in.IsApproved {
		return empty, Forbidden
	}
	clients, err := g.Store.SDXCatalog(ctx, "", in.ClientID, "", false)
	if err != nil {
		return empty, err
	}
	if len(clients) != 1 {
		return empty, MissingClient
	}
	clientOrg := stringValue(object(clients[0]["organization"])["name"])
	if !approve && org != clientOrg {
		return empty, data.ErrClientOrg
	}
	if in.ServiceID == "" {
		return empty, MissingService
	}
	services, err := g.Store.Specs(ctx, "", in.ServiceID)
	if err != nil {
		return empty, err
	}
	if len(services) != 1 {
		return empty, MissingService
	}
	provider := object(services[0]["subsystem"])
	if approve {
		if object(provider["organization"])["name"] != org || in.IsActive != nil && org != clientOrg {
			return empty, Forbidden
		}
		ns := stringValue(object(provider["gateway"])["id"])
		if ns == "" {
			return empty, Forbidden
		}
		perms, err := g.KC.Access(ctx, token, ns+"#Connection.Manage")
		if err != nil {
			return empty, err
		}
		if !slices.ContainsFunc(perms, func(p data.Permission) bool { return p.Name == ns && slices.Contains(p.Scopes, "Connection.Manage") }) {
			return empty, Forbidden
		}
	}
	result, err := g.Store.ChangeConnection(ctx, in, approve)
	if err == nil && result.Result == "created" && os.Getenv("EMAIL_ENABLED") == "true" {
		pat, e := g.KC.Login(ctx)
		if e == nil {
			access, e := g.KC.SubsystemAccess(ctx, pat, stringValue(provider["clientId"]))
			if e == nil {
				target := strings.TrimRight(os.Getenv("SDX_UI_URL"), "/") + "/connections?org=" + url.QueryEscape(stringValue(object(provider["organization"])["name"]))
				for _, m := range access.Members {
					if slices.Contains(m.Roles, "access-manager") {
						data.Notify(ctx, m.Member.Email, "Connection Request - "+in.ServiceID, `<p>Please review the connection request for `+html.EscapeString(in.ServiceID)+`.</p><a href="`+html.EscapeString(target)+`">Review connection</a>`)
					}
				}
			}
		}
	}
	if err == nil && result.Result == "updated" && approve && *in.IsApproved {
		data.Notify(ctx, result.Email, "Connection Request Approved - "+in.ServiceID, "<p>Your connection request was approved.</p>")
	}
	return result, err
}
