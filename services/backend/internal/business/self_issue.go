package business

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (g Gateways) Generate(ctx context.Context, token, ns, client string, in data.IssueInput) (string, error) {
	if token == "" || !validName.MatchString(ns) {
		return "", Forbidden
	}
	const scope = "CredentialIssuer.Generate"
	perms, err := g.KC.Access(ctx, token, ns+"#"+scope)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(perms, func(p data.Permission) bool { return p.Name == ns && slices.Contains(p.Scopes, scope) }) {
		return "", Forbidden
	}
	actor := auditActor(token)
	if actor == "Unknown Actor" {
		return "", Forbidden
	}
	if client != "" {
		return g.rotate(ctx, func(apply func(data.Rotation) (string, error)) error {
			return g.Store.RotateGateway(ctx, ns, actor, client, apply)
		})
	}
	if in.EnvironmentAppID == "" || (in.Application.AppID == "" && strings.TrimSpace(in.Application.Name) == "") {
		return "", data.ErrRequest
	}
	for k, v := range in.Labels {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
			return "", data.ErrRequest
		}
	}
	in.NewID, _ = Identifier("v3", "application")
	return g.issue(ctx, func(apply func(data.PendingKey) (data.IssuedKey, error)) error {
		return g.Store.IssueGateway(ctx, ns, actor, in, apply)
	})
}

func auditActor(token string) string {
	// Keycloak has authenticated this exact token via UMA. Use its client name only for audit.
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "Unknown Actor"
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	var user struct {
		Name     string
		Username string `json:"preferred_username"`
		Azp      string
	}
	if err != nil || json.Unmarshal(claims, &user) != nil {
		return "Unknown Actor"
	}
	actor := user.Name
	if actor == "" {
		actor = user.Username
	}
	if actor == "" {
		actor = user.Azp
	}
	if actor == "" {
		return "Unknown Actor"
	}
	return actor
}
