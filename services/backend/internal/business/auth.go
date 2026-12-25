package business

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

type Auth struct {
	Verifier                    *oidc.IDTokenVerifier
	Client, Resource, CLIClient string
}

func NewAuth(issuer, jwks, client, resource string) *Auth {
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: 8 * time.Second})
	// Keycloak access tokens identify the OAuth client via azp. Audience may be the resource server.
	return &Auth{Verifier: oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, jwks), &oidc.Config{SkipClientIDCheck: true, SupportedSigningAlgs: []string{"RS256"}}), Client: client, Resource: resource}
}

func (a *Auth) Verify(ctx context.Context, raw string) (data.Identity, error) {
	return a.verify(ctx, raw, a.Client)
}

// VerifyGatewayBearer also accepts the configured device-login client.
// Browser sessions and proxy-forwarded tokens remain portal-only.
func (a *Auth) VerifyGatewayBearer(ctx context.Context, raw string) (data.Identity, error) {
	return a.verify(ctx, raw, a.Client, a.CLIClient)
}

func (a *Auth) verify(ctx context.Context, raw string, clients ...string) (data.Identity, error) {
	var u data.Identity
	token, err := a.Verifier.Verify(ctx, raw)
	if err != nil {
		return u, err
	}
	var c struct {
		Client           string `json:"azp"`
		Type             string `json:"typ"`
		Username         string `json:"preferred_username"`
		Provider         string `json:"identity_provider"`
		ProviderUsername string `json:"provider_username"`
		GUID             string `json:"provider_user_guid"`
		Business         string `json:"business_name"`
		Name, Email      string
		Groups           []string
		Access           map[string]struct{ Roles []string } `json:"resource_access"`
	}
	if token.Claims(&c) != nil || c.Type != "Bearer" || c.Client == "" || !slices.Contains(clients, c.Client) || token.Subject == "" || c.Username == "" {
		return u, errors.New("invalid portal token")
	}
	u = data.Identity{Sub: token.Subject, Name: c.Name, Username: c.Username, Email: c.Email, Provider: c.Provider, ProviderGUID: c.GUID, ProviderUsername: c.ProviderUsername, Business: c.Business, Groups: c.Groups}
	if u.Name == "" {
		u.Name = c.ProviderUsername
	}
	for _, role := range c.Access[a.Resource].Roles {
		if slices.Contains([]string{"developer", "api-manager", "api-owner", "aps-admin", "credential-admin"}, role) {
			u.Roles = append(u.Roles, role)
		}
	}
	role := "developer"
	if u.Provider != "" {
		role = u.Provider + "-user"
	}
	u.Roles = append(u.Roles, "portal-user", role)
	return u, nil
}
