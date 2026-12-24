package data

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/url"
	"slices"
)

type Registration struct {
	IssuerURL, ClientID, ClientSecret, ClientRegistration, Authenticator, AvailableScopes, Mappers, AvailableRoles, Audience string
}
type ClientControls struct {
	ClientGenCertificate bool   `json:"clientGenCertificate"`
	JWKSURL              string `json:"jwksUrl"`
	ClientCertificate    string `json:"clientCertificate"`
}

func registration(ctx context.Context, tx pgx.Tx, env string) (Registration, error) {
	var cfg Registration
	err := tx.QueryRow(ctx, `select d->>'issuerUrl',d->>'clientId',d->>'clientSecret',d->>'clientRegistration',i."clientAuthenticator",coalesce(i."availableScopes",'[]'),coalesce(i."clientMappers",'[]'),coalesce(i."clientRoles",'[]'),case when parent.id is null then '' else public_env->>'clientId' end
 from "Environment" e join "Product" p on p.id=e.product join "CredentialIssuer" i on i.id=e."credentialIssuer" and i.namespace=p.namespace and i.flow=e.flow
 left join "CredentialIssuer" parent on parent.id=i."inheritFrom" and parent."isShared"
 cross join lateral jsonb_array_elements(i."environmentDetails"::jsonb) public_env
 cross join lateral jsonb_array_elements(coalesce(parent."environmentDetails",i."environmentDetails")::jsonb) d where e.id::text=$1 and d->>'environment'=e.name and e.flow='client-credentials' and public_env->>'environment'=e.name and (i."inheritFrom" is null or parent.id is not null) for share of i`, env).Scan(&cfg.IssuerURL, &cfg.ClientID, &cfg.ClientSecret, &cfg.ClientRegistration, &cfg.Authenticator, &cfg.AvailableScopes, &cfg.Mappers, &cfg.AvailableRoles, &cfg.Audience)
	return cfg, err
}

func (k Keycloak) RegistrationToken(ctx context.Context, c Registration) (string, error) {
	if c.IssuerURL != k.Issuer || c.ClientRegistration != "managed" || c.ClientID == "" || c.ClientSecret == "" {
		return "", ErrFlow
	}
	return (Keycloak{Issuer: k.Issuer, Client: c.ClientID, Secret: c.ClientSecret}).Login(ctx)
}

func (k Keycloak) Register(ctx context.Context, token string, body map[string]any) (string, error) {
	var client struct {
		ID, ClientID string
		Enabled      bool
	}
	err := call(ctx, "POST", k.Issuer+"/clients-registrations/default", token, body, &client)
	if err == nil && (client.ID == "" || client.ClientID != body["clientId"] || client.Enabled != body["enabled"]) {
		return "", errors.New("unexpected registration response")
	}
	return client.ID, err
}
func (k Keycloak) RemoveRegistration(ctx context.Context, token, id string) error {
	return call(ctx, "DELETE", k.Issuer+"/clients-registrations/default/"+url.PathEscape(id), token, nil, nil)
}
func (k Keycloak) AddConsumer(ctx context.Context, id string, tags []string) (string, error) {
	var c Ref
	err := call(ctx, "POST", k.Kong+"/consumers", "", map[string]any{"username": id, "custom_id": id, "tags": tags}, &c)
	if err == nil && c.ID == "" {
		return "", errors.New("missing consumer ID")
	}
	return c.ID, err
}

type ManagedClient struct {
	Registration
	ID, ClientID  string
	Scopes, Roles []string
}

func loadClient(ctx context.Context, tx pgx.Tx, env, raw string) (ManagedClient, error) {
	var c ManagedClient
	var ref struct{ ID, ClientID string }
	if json.Unmarshal([]byte(raw), &ref) != nil || ref.ID == "" || ref.ClientID == "" {
		return c, ErrRequest
	}
	c.ID, c.ClientID = ref.ID, ref.ClientID
	var err error
	c.Registration, err = registration(ctx, tx, env)
	return c, err
}

// Keycloak manages scope mappings through dedicated subresources. Only
// change scopes governed by this profile and preserve realm defaults.
func (k Keycloak) SetClient(ctx context.Context, c ManagedClient, enabled bool) (func() error, error) {
	tok, err := k.RegistrationToken(ctx, c.Registration)
	if err != nil {
		return nil, err
	}
	uri := k.admin() + "/clients/" + url.PathEscape(c.ID)
	var before struct {
		ClientID              string
		Enabled, PublicClient bool
		DefaultClientScopes   []string
	}
	if err = call(ctx, "GET", uri, tok, nil, &before); err != nil {
		return nil, err
	}
	if before.ClientID != c.ClientID || before.PublicClient {
		return nil, ErrRequest
	}
	var available []string
	if json.Unmarshal([]byte(c.AvailableScopes), &available) != nil {
		return nil, ErrFlow
	}
	var changes []func() error
	undo := func() error {
		var result error
		for j := len(changes) - 1; j >= 0; j-- {
			result = errors.Join(result, changes[j]())
		}
		return result
	}
	if len(c.Roles) > 0 && !slices.Contains(available, "roles") {
		available = append(available, "roles")
	}
	if len(available) > 0 {
		var scopes []struct{ ID, Name string }
		if err = call(ctx, "GET", k.admin()+"/client-scopes", tok, nil, &scopes); err != nil {
			return nil, err
		}
		for _, name := range available {
			want, has := slices.Contains(c.Scopes, name), slices.Contains(before.DefaultClientScopes, name)
			if want == has {
				continue
			}
			idx := slices.IndexFunc(scopes, func(s struct{ ID, Name string }) bool { return s.Name == name })
			if idx < 0 || scopes[idx].ID == "" {
				return undo, ErrFlow
			}
			path := uri + "/default-client-scopes/" + url.PathEscape(scopes[idx].ID)
			method, reverse := "PUT", "DELETE"
			if !want {
				method, reverse = reverse, method
			}
			if err = call(ctx, method, path, tok, nil, nil); err != nil {
				return undo, err
			}
			changes = append(changes, func() error { return call(context.WithoutCancel(ctx), reverse, path, tok, nil, nil) })
		}
	}
	if len(c.Roles) > 0 || c.AvailableRoles != "" && c.AvailableRoles != "[]" {
		if err = k.syncRoles(ctx, tok, c, &changes); err != nil {
			return undo, err
		}
	}
	if before.Enabled != enabled {
		if err = call(ctx, "PUT", uri, tok, map[string]bool{"enabled": enabled}, nil); err != nil {
			return undo, err
		}
		changes = append(changes, func() error {
			return call(context.WithoutCancel(ctx), "PUT", uri, tok, map[string]bool{"enabled": before.Enabled}, nil)
		})
	}
	return undo, nil
}

func (s *Store) EditClient(ctx context.Context, ns, id, env, controls string, apply func(ManagedClient) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var raw string
		var request int
		err := tx.QueryRow(ctx, `select sa."credentialReference",r.id from "ServiceAccess" sa join "AccessRequest" r on r."serviceAccess"=sa.id join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product where p.namespace=$1 and sa.consumer::text=$2 and e.id::text=$3 and e.flow='client-credentials' and sa.active and r."isApproved" for update of sa,r,e,p`, ns, id, env).Scan(&raw, &request)
		if err != nil {
			return err
		}
		c, err := loadClient(ctx, tx, env, raw)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `update "AccessRequest" set controls=$1,"updatedAt_utc"=now() where id=$2`, controls, request); err != nil {
			return err
		}
		return apply(c)
	})
}
func (s *Store) ClientDetails(ctx context.Context, ns, id, env string, byAccess bool) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, `select json_build_object('getConsumerProdEnvAccess',json_build_object(
 'productName',p.name,'environment',json_build_object('id',e.id::text,'name',e.name,'additionalDetailsToRequest',e."additionalDetailsToRequest"),
 'plugins',json_build_array(),'revocable',false,'authorization',case when i.id is not null then json_build_object('credentialIssuer',json_build_object('name',i.name,'availableScopes',i."availableScopes",'clientRoles',i."clientRoles"),'defaultClientScopes',coalesce(r.controls::json->'defaultClientScopes','[]'),'roles',coalesce(r.controls::json->'roles','[]')) end,
 'request',json_build_object('id',r.id::text,'additionalDetails',r."additionalDetails",'createdAt',r."createdAt_utc"),'requestApprover',json_build_object('name',u.name)))
 from "ServiceAccess" sa join "AccessRequest" r on r."serviceAccess"=sa.id join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product left join "CredentialIssuer" i on i.id=e."credentialIssuer" and i.namespace=p.namespace left join "User" u on u.id=r."updatedBy"
 where p.namespace=$1 and (case when $4 then sa.id else sa.consumer end)::text=$2 and e.id::text=$3 and sa.active and r."isApproved"`, ns, id, env, byAccess).Scan(&result)
	return result, err
}

type clientRole struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Restrict both service-account grants and token mappings to the issuer's
// role client. Changes outside the managed roles are left untouched.
func (k Keycloak) syncRoles(ctx context.Context, tok string, c ManagedClient, undo *[]func() error) error {
	roleName := c.Registration.ClientID
	if c.Audience != "" {
		roleName = c.Audience
	}
	var clients []struct{ ID, ClientID string }
	if err := call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(roleName), tok, nil, &clients); err != nil {
		return err
	}
	if len(clients) != 1 || clients[0].ClientID != roleName || clients[0].ID == "" {
		return ErrRequest
	}
	roleClient := url.PathEscape(clients[0].ID)
	clientURL := k.admin() + "/clients/" + url.PathEscape(c.ID)
	var user Ref
	if err := call(ctx, "GET", clientURL+"/service-account-user", tok, nil, &user); err != nil {
		return err
	}
	if user.ID == "" {
		return ErrRequest
	}
	var roles []clientRole
	if err := call(ctx, "GET", k.admin()+"/clients/"+roleClient+"/roles?max=1000", tok, nil, &roles); err != nil {
		return err
	}
	var managed []string
	if json.Unmarshal([]byte(c.AvailableRoles), &managed) != nil {
		return ErrFlow
	}
	for _, name := range c.Roles {
		if !slices.ContainsFunc(roles, func(r clientRole) bool { return r.Name == name }) {
			return ErrRequest
		}
	}
	for _, path := range []string{k.admin() + "/users/" + url.PathEscape(user.ID) + "/role-mappings/clients/" + roleClient, clientURL + "/scope-mappings/clients/" + roleClient} {
		var assigned []clientRole
		if err := call(ctx, "GET", path, tok, nil, &assigned); err != nil {
			return err
		}
		for _, r := range roles {
			if !slices.Contains(managed, r.Name) {
				continue
			}
			has := slices.ContainsFunc(assigned, func(existing clientRole) bool { return existing.ID == r.ID })
			want := slices.Contains(c.Roles, r.Name)
			if want == has {
				continue
			}
			method, reverse := "POST", "DELETE"
			if !want {
				method, reverse = reverse, method
			}
			body := []clientRole{r}
			if err := call(ctx, method, path, tok, body, nil); err != nil {
				return err
			}
			*undo = append(*undo, func() error { return call(context.WithoutCancel(ctx), reverse, path, tok, body, nil) })
		}
	}
	return nil
}

func (k Keycloak) ClientAuthorization(ctx context.Context, c ManagedClient) (map[string]any, error) {
	tok, err := k.RegistrationToken(ctx, c.Registration)
	if err != nil {
		return nil, err
	}
	base := k.admin() + "/clients/"
	target := base + url.PathEscape(c.ID)
	var user Ref
	if err = call(ctx, "GET", target+"/service-account-user", tok, nil, &user); err != nil {
		return nil, err
	}
	client := c.Registration.ClientID
	if c.Audience != "" {
		client = c.Audience
	}
	var clients []struct{ ID, ClientID string }
	if err = call(ctx, "GET", base+"?clientId="+url.QueryEscape(client), tok, nil, &clients); err != nil {
		return nil, err
	}
	if len(clients) != 1 || clients[0].ClientID != client || user.ID == "" || clients[0].ID == "" {
		return nil, ErrRequest
	}
	out := map[string]any{"id": user.ID, "consumerType": "client", "optionalScopes": []string{}}
	for field, uri := range map[string]string{"defaultScopes": target + "/default-client-scopes", "clientRoles": k.admin() + "/users/" + url.PathEscape(user.ID) + "/role-mappings/clients/" + url.PathEscape(clients[0].ID)} {
		var roles []clientRole
		if err = call(ctx, "GET", uri, tok, nil, &roles); err != nil {
			return nil, err
		}
		names := []string{}
		for _, role := range roles {
			names = append(names, role.Name)
		}
		out[field] = names
	}
	return out, nil
}
