package business

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"os"
	"regexp"
	"slices"
	"strings"
)

func (g Gateways) IssuerAdmin(ctx context.Context, token, ns string) error {
	if !validName.MatchString(ns) {
		return Forbidden
	}
	list, err := g.KC.Access(ctx, token, ns+"#CredentialIssuer.Admin")
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Name == ns && slices.Contains(p.Scopes, "CredentialIssuer.Admin") {
			return nil
		}
	}
	return Forbidden
}

var separators = regexp.MustCompile("[^a-z0-9]+")

func MaskDetails(raw string, shared bool, profile string) (string, error) {
	var envs []map[string]any
	if err := json.Unmarshal([]byte(raw), &envs); err != nil {
		return "", err
	}
	for j, e := range envs {
		masked := map[string]any{"exists": true}
		for _, k := range []string{"environment", "issuerUrl", "clientId", "clientRegistration"} {
			if v, ok := e[k].(string); ok {
				masked[k] = v
			}
		}
		if shared {
			name := "ap-" + strings.Trim(separators.ReplaceAllString(strings.ToLower(profile), "-"), "-")
			if env, _ := e["environment"].(string); env != "prod" {
				name += "-" + env
			}
			masked["clientId"] = name
			masked["clientRegistration"] = "shared-idp"
		} else {
			for _, k := range []string{"clientSecret", "initialAccessToken"} {
				if v, _ := e[k].(string); v != "" {
					masked[k] = "****"
				}
			}
		}
		envs[j] = masked
	}
	b, err := json.Marshal(envs)
	return string(b), err
}
func ValidateIssuer(d map[string]string, update bool) error {
	if strings.TrimSpace(d["name"]) == "" || d["flow"] != "client-credentials" || !slices.Contains([]string{"client-secret", "client-jwt", "client-jwt-jwks-url"}, d["clientAuthenticator"]) {
		return Unsupported
	}
	if _, ok := d["environmentDetails"]; !ok && update {
		return nil
	}
	var envs []map[string]any
	if json.Unmarshal([]byte(d["environmentDetails"]), &envs) != nil || len(envs) == 0 {
		return InvalidGateway
	}
	seen := map[string]bool{}
	for _, e := range envs {
		name, _ := e["environment"].(string)
		if name == "" || seen[name] || e["clientRegistration"] != "managed" {
			return InvalidGateway
		}
		seen[name] = true
	}
	return nil
}

// Inherited profiles use the parent's registration credentials only on the
// server. The child stores the generated audience and public issuer URL.
func (g Gateways) CreateShared(ctx context.Context, ns, uid, parent string, byName bool, d map[string]string) (string, error) {
	if parent == "" || d["flow"] != "client-credentials" || strings.TrimSpace(d["name"]) == "" || !slices.Contains([]string{"client-secret", "client-jwt", "client-jwt-jwks-url"}, d["clientAuthenticator"]) {
		return "", Unsupported
	}
	rows, err := g.Store.Issuers(ctx, ns, "", "", true)
	if err != nil {
		return "", err
	}
	key := "id"
	if byName {
		key = "name"
	}
	for _, row := range rows {
		if row[key] != parent {
			continue
		}
		raw, _ := row["environmentDetails"].(string)
		visible, err := MaskDetails(raw, true, d["name"])
		if err != nil {
			return "", err
		}
		var envs []struct{ ClientID, IssuerURL, ClientSecret, ClientRegistration string }
		var generated []struct{ ClientID string }
		if json.Unmarshal([]byte(raw), &envs) != nil || json.Unmarshal([]byte(visible), &generated) != nil || len(envs) == 0 || len(generated) != len(envs) {
			return "", Unsupported
		}
		var rollback []func() error
		fail := func(err error) (string, error) {
			for _, remove := range rollback {
				err = errors.Join(err, remove())
			}
			return "", err
		}
		for j, e := range envs {
			client := generated[j].ClientID
			token, err := g.KC.RegistrationToken(ctx, data.Registration{IssuerURL: e.IssuerURL, ClientID: e.ClientID, ClientSecret: e.ClientSecret, ClientRegistration: e.ClientRegistration})
			if err != nil {
				return fail(err)
			}
			body := map[string]any{"clientId": client, "enabled": true, "publicClient": false, "bearerOnly": true, "serviceAccountsEnabled": false, "standardFlowEnabled": false, "fullScopeAllowed": false, "protocol": "openid-connect", "clientAuthenticatorType": "client-jwt", "baseUrl": strings.TrimRight(os.Getenv("EXTERNAL_URL"), "/") + "/ext/shared-idp/ns/" + ns + "/client/" + client}
			if _, err = g.KC.Register(ctx, token, body); err != nil {
				return fail(err)
			}
			rollback = append(rollback, func() error { return g.KC.RemoveRegistration(context.WithoutCancel(ctx), token, client) })
		}
		d["environmentDetails"] = visible
		d["parentID"] = row["id"].(string)
		d["profileClient"] = strings.Trim(separators.ReplaceAllString(strings.ToLower(d["name"]), "-"), "-")
		id, err := g.Store.SaveIssuer(ctx, ns, uid, "", d)
		if err != nil {
			return fail(err)
		}
		return id, nil
	}
	return "", Forbidden
}
