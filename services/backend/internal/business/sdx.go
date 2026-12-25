package business

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"regexp"
	"strings"
)

type SDXStore interface {
	PersonalActivity(context.Context, string, int, int, bool) ([]map[string]any, error)
	SDXEvent(context.Context, string, string, string, map[string]any, any) error
	SDXActivity(context.Context, string, bool, int, int) ([]map[string]any, error)
	SpecStore
	RuntimeStore
	ConnectionStore
	SDXCatalog(context.Context, string, string, string, bool) ([]map[string]any, error)
	Subsystems(context.Context, string) (json.RawMessage, error)
	ChangeSubsystem(context.Context, string, data.Subsystem, bool, func(string) (bool, error)) (map[string]any, error)
}

var ErrSubsystemName = errors.New("Subsystem name must be between 3 and 20 uppercase alpha-numeric characters (including special character '-')")
var subsystemName = regexp.MustCompile("^[A-Z0-9-]{3,20}$")

func (g Gateways) ChangeSubsystem(ctx context.Context, pat, org string, in data.Subsystem, remove bool) (map[string]any, error) {
	if !remove && !subsystemName.MatchString(in.Name) {
		return nil, ErrSubsystemName
	}
	if len(in.Integrations) > 1 || len(in.Integrations) == 1 && strings.TrimSpace(in.Integrations[0].Client) == "" {
		return nil, data.ErrRequest
	}
	return g.Store.ChangeSubsystem(ctx, org, in, remove, func(ns string) (bool, error) { return g.KC.RemoveEdge(ctx, pat, org, ns) })
}
func (g Gateways) CatalogAccess(ctx context.Context, token, org string) ([]map[string]any, error) {
	pat, err := g.OrganizationToken(ctx, token, org, "GroupAccess.Manage")
	if err != nil {
		return nil, err
	}
	access, err := g.KC.OrganizationAccess(ctx, pat, org)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, m := range access.Members {
		out = append(out, map[string]any{"member": map[string]string{"email": m.Member.Email, "name": m.Member.Name}, "roles": m.Roles})
	}
	return out, nil
}
