package business

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/url"
	"os"
	"slices"
	"strings"
)

func signingKeys() (string, string, error) {
	k, err := rsa.GenerateKey(rand.Reader, 4096)
	if err != nil {
		return "", "", err
	}
	public, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return "", "", err
	}
	private, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})), nil
}
func (g Gateways) issueClient(ctx context.Context, p data.PendingKey, tags []string) (key data.IssuedKey, credential []byte, undo func() error, err error) {
	tok, err := g.KC.RegistrationToken(ctx, p.Config)
	if err != nil {
		return
	}
	attrs := map[string]string{}
	body := map[string]any{"clientId": p.ClientID, "publicClient": false, "enabled": p.Automatic, "standardFlowEnabled": false, "directAccessGrantsEnabled": false, "serviceAccountsEnabled": true, "fullScopeAllowed": false, "protocol": "openid-connect", "clientAuthenticatorType": "client-jwt", "attributes": attrs, "defaultClientScopes": []string{}, "optionalClientScopes": []string{}}
	endpoint := p.Config.IssuerURL + "/protocol/openid-connect/token"
	ref := map[string]string{"clientId": p.ClientID, "tokenEndpoint": endpoint}
	out := map[string]any{"clientId": p.ClientID, "flow": p.Flow, "tokenEndpoint": endpoint, "clientSecret": nil, "issuer": nil, "clientPrivateKey": nil, "clientPublicKey": nil}
	auth := p.Config.Authenticator
	if auth == "client-jwt-jwks-url" && p.Controls.ClientCertificate != "" && p.Controls.JWKSURL == "" {
		auth = "client-jwt"
	}
	switch auth {
	case "client-secret":
		if p.Controls.ClientGenCertificate || p.Controls.ClientCertificate != "" || p.Controls.JWKSURL != "" {
			err = Forbidden
			return
		}
		body["clientAuthenticatorType"] = "client-secret"
		body["secret"] = rand.Text()
		out["clientSecret"] = body["secret"]
	case "client-jwt":
		public := p.Controls.ClientCertificate
		if p.Controls.ClientGenCertificate {
			var private string
			public, private, err = signingKeys()
			if err != nil {
				return
			}
			out["clientPublicKey"], out["clientPrivateKey"] = public, private
		}
		if !validPublicKey(public) {
			err = InvalidCertificate
			return
		}
		attrs["jwt.credential.public.key"] = public
		ref["clientCertificate"] = public
	case "client-jwt-jwks-url":
		u, e := url.Parse(p.Controls.JWKSURL)
		if e != nil || u.Hostname() == "" || u.User != nil || !slices.Contains([]string{"http", "https"}, u.Scheme) || !slices.Contains(strings.Split(os.Getenv("PORTAL_JWKS_ORIGINS"), ","), u.Scheme+"://"+u.Host) {
			err = Forbidden
			return
		}
		attrs["jwks.url"] = u.String()
		attrs["use.jwks.url"] = "true"
		ref["jwksUrl"] = u.String()
	default:
		err = Unsupported
		return
	}
	if p.Config.Authenticator != "client-secret" {
		out["issuer"] = p.Config.IssuerURL
		ref["issuer"] = p.Config.IssuerURL
	}
	var mappers []struct{ Name, DefaultValue string }
	if p.Config.Mappers != "" && json.Unmarshal([]byte(p.Config.Mappers), &mappers) != nil {
		err = Unsupported
		return
	}
	if p.Config.Audience != "" {
		mappers = append(mappers, struct{ Name, DefaultValue string }{"audience", p.Config.Audience})
	}
	var protocols []map[string]any
	for _, m := range mappers {
		if m.Name != "audience" || m.DefaultValue == "" {
			continue
		}
		protocols = append(protocols, map[string]any{"protocol": "openid-connect", "name": "audience-" + m.DefaultValue, "protocolMapper": "oidc-audience-mapper", "config": map[string]string{"included.client.audience": m.DefaultValue, "access.token.claim": "true"}})
	}
	if len(protocols) > 0 {
		body["protocolMappers"] = protocols
	}
	ref["id"], err = g.KC.Register(ctx, tok, body)
	if err != nil {
		return
	}
	undo = func() error { return g.KC.RemoveRegistration(context.WithoutCancel(ctx), tok, p.ClientID) }
	key.Tags = tags
	key.Consumer, err = g.KC.AddConsumer(ctx, p.ClientID, tags)
	if err != nil {
		return
	}
	key.Reference, err = json.Marshal(ref)
	if err != nil {
		return
	}
	credential, err = json.Marshal(out)
	return
}

func (g Gateways) setScopes(ctx context.Context, c data.ManagedClient, raw string) (func() error, error) {
	var controls map[string][]string
	var available []string
	if json.Unmarshal([]byte(raw), &controls) != nil || controls == nil || json.Unmarshal([]byte(c.AvailableScopes), &available) != nil {
		return nil, Unsupported
	}
	for k, v := range controls {
		if k == "defaultClientScopes" || k == "roles" {
			continue
		}
		if len(v) != 0 || k != "plugins" && k != "roles" {
			return nil, Unsupported
		}
	}
	c.Scopes = []string{}
	for _, scope := range controls["defaultClientScopes"] {
		if !slices.Contains(available, scope) || scope == "" {
			return nil, Forbidden
		}
		if !slices.Contains(c.Scopes, scope) {
			c.Scopes = append(c.Scopes, scope)
		}
	}
	var roles []string
	if c.AvailableRoles != "" && json.Unmarshal([]byte(c.AvailableRoles), &roles) != nil {
		return nil, Unsupported
	}
	for _, name := range controls["roles"] {
		if name == "" || !slices.Contains(roles, name) || slices.Contains(c.Roles, name) {
			return nil, Forbidden
		}
		c.Roles = append(c.Roles, name)
	}
	if len(c.Roles) > 0 && !slices.Contains(c.Scopes, "roles") {
		c.Scopes = append(c.Scopes, "roles")
	}
	return g.KC.SetClient(ctx, c, true)
}

func (g Gateways) EditClient(ctx context.Context, ns, id, env, controls string) error {
	var restore func() error
	err := g.Store.EditClient(ctx, ns, id, env, controls, func(c data.ManagedClient) error {
		var err error
		restore, err = g.setScopes(ctx, c, controls)
		return err
	})
	if err != nil && restore != nil {
		return errors.Join(err, restore())
	}
	return err
}

var InvalidCertificate = errors.New("Certificate failed validation.")

func validPublicKey(public string) bool {
	block, rest := pem.Decode([]byte(public))
	if block == nil || block.Type != "PUBLIC KEY" || strings.TrimSpace(string(rest)) != "" {
		return false
	}
	pk, err := x509.ParsePKIXPublicKey(block.Bytes)
	k, ok := pk.(*rsa.PublicKey)
	return err == nil && ok && k.N.BitLen() >= 2048
}

func (g Gateways) Rotate(ctx context.Context, uid, id string) (string, error) {
	return g.rotate(ctx, func(apply func(data.Rotation) (string, error)) error {
		return g.Store.Rotate(ctx, uid, id, func(r data.Rotation) error {
			if r.Client.Authenticator == "client-jwt" {
				return Unsupported
			}
			_, err := apply(r)
			return err
		})
	})
}
func (g Gateways) rotate(ctx context.Context, save func(func(data.Rotation) (string, error)) error) (string, error) {
	var out []byte
	err := save(func(r data.Rotation) (string, error) {
		credential := map[string]string{"flow": r.Flow, "clientId": r.ClientID}
		switch r.Flow {
		case "kong-api-key-acl", "kong-api-key-only":
			credential["apiKey"] = rand.Text()
			if err := g.KC.RotateKey(ctx, r, credential["apiKey"]); err != nil {
				return "", err
			}
		case "client-credentials":
			if r.Client.Authenticator == "client-jwt" {
				public, private, err := signingKeys()
				if err != nil {
					return "", err
				}
				if err = g.KC.RotateSigningKey(ctx, r.Client, public); err != nil {
					return "", err
				}
				credential["clientPublicKey"], credential["clientPrivateKey"] = public, private
			} else if r.Client.Authenticator != "client-secret" {
				return "", Unsupported
			} else {
				secret, err := g.KC.RotateSecret(ctx, r.Client)
				if err != nil {
					return "", err
				}
				credential["clientSecret"] = secret
			}
			credential["issuer"] = r.Client.IssuerURL
			credential["tokenEndpoint"] = r.Client.IssuerURL + "/protocol/openid-connect/token"

		default:
			return "", Unsupported
		}
		var err error
		out, err = json.Marshal(credential)
		return credential["clientPublicKey"], err
	})
	if errors.Is(err, data.ErrRequest) {
		return "", Forbidden
	}
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (g Gateways) UpdateJWT(ctx context.Context, owner, id string, c data.ClientControls) error {
	if owner == "" || id == "" || c.ClientGenCertificate || (c.JWKSURL == "") == (c.ClientCertificate == "") {
		return Forbidden
	}
	if c.JWKSURL != "" {
		u, err := url.Parse(c.JWKSURL)
		if err != nil || u.Hostname() == "" || u.User != nil || !slices.Contains([]string{"https", "http"}, u.Scheme) || !slices.Contains(strings.Split(os.Getenv("PORTAL_JWKS_ORIGINS"), ","), u.Scheme+"://"+u.Host) {
			return Forbidden
		}
	} else if !validPublicKey(c.ClientCertificate) {
		return InvalidCertificate
	}
	return g.Store.UpdateJWT(ctx, owner, id, c, func(r data.Rotation) error { return g.KC.SetJWT(ctx, r.Client, c) })
}
