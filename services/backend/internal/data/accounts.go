package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
)

type Account struct {
	ClientID, Secret, Namespace, ResourceID, Environment string
	Scopes                                               []string
}

func (k Keycloak) Provision(ctx context.Context, pat string, a Account, save func(string, string) error) (err error) {
	registration := k.Issuer + "/clients-registrations/default"
	var client struct{ ID string }
	err = call(ctx, "POST", registration, pat, map[string]any{
		"clientId": a.ClientID, "secret": a.Secret, "clientAuthenticatorType": "client-secret", "enabled": true,
		"serviceAccountsEnabled": true, "standardFlowEnabled": false, "implicitFlowEnabled": false, "directAccessGrantsEnabled": false,
		"publicClient": false, "fullScopeAllowed": false, "protocol": "openid-connect", "defaultClientScopes": []string{}, "optionalClientScopes": []string{},
	}, &client)
	if err != nil {
		return err
	}
	// Undo external objects in reverse order when a later operation fails.
	undo := []struct{ endpoint, token string }{{registration + "/" + url.PathEscape(a.ClientID), pat}}
	defer func() {
		if err != nil {
			for i := len(undo) - 1; i >= 0; i-- {
				step := undo[i]
				err = errors.Join(err, call(context.WithoutCancel(ctx), "DELETE", step.endpoint, step.token, nil, nil))
			}
		}
	}()
	var consumer struct{ ID string }
	if err = call(ctx, "POST", k.Kong+"/consumers", "", map[string]any{"username": a.ClientID, "custom_id": a.ClientID, "tags": []string{}}, &consumer); err != nil {
		return err
	}
	if consumer.ID == "" || client.ID == "" {
		return errors.New("missing provisioned identifier")
	}
	undo = append(undo, struct{ endpoint, token string }{k.Kong + "/consumers/" + url.PathEscape(consumer.ID), ""})
	var policy struct{ ID string }
	policyURL := k.authorizationIssuer() + "/authz/protection/uma-policy/"
	if err = call(ctx, "POST", policyURL+url.PathEscape(a.ResourceID), pat, map[string]any{"name": a.ClientID, "description": "Service Acct " + a.ClientID, "clients": []string{a.ClientID}, "scopes": a.Scopes}, &policy); err != nil {
		return err
	}
	if policy.ID != "" {
		undo = append(undo, struct{ endpoint, token string }{policyURL + url.PathEscape(policy.ID), pat})
	}
	return save(client.ID, consumer.ID)
}

func (s *Store) SaveAccount(ctx context.Context, a Account, client, consumer string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var pk int
		err := tx.QueryRow(ctx, `insert into "GatewayConsumer"(username,"customId","extSource","extForeignKey","extRecordHash",tags,"aclGroups","createdAt_utc","updatedAt_utc") values($1,$1,'kong',$2,'','[]','[]',now() at time zone 'UTC',now() at time zone 'UTC') returning id`, a.ClientID, consumer).Scan(&pk)
		if err != nil {
			return err
		}
		ref, _ := json.Marshal(map[string]string{"id": client, "clientId": a.ClientID})
		_, err = tx.Exec(ctx, `insert into "ServiceAccess"(name,namespace,active,"aclEnabled","consumerType","credentialReference","clientRoles",consumer,"productEnvironment","createdAt_utc","updatedAt_utc") values($1,$2,true,false,'client',$3,'[]',$4,$5::text::integer,now() at time zone 'UTC',now() at time zone 'UTC')`, a.ClientID, a.Namespace, string(ref), pk, a.Environment)
		return err
	})
}

func (s *Store) Accounts(ctx context.Context, name string, unlinked bool) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_build_object('id',id::text,'name',name,'createdAt',to_char("createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')) order by "createdAt_utc" desc),'[]') from "ServiceAccess" where namespace=$1 and "consumerType"='client' and application is null and ("productEnvironment" is null)=$2`, name, unlinked).Scan(&out)
	return out, err
}

func (s *Store) DeleteAccount(ctx context.Context, ns, id, slug string, remove func(string, string) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var name, external string
		var consumer int
		err := tx.QueryRow(ctx, `select sa.name,c."extForeignKey",c.id from "ServiceAccess" sa join "GatewayConsumer" c on c.id=sa.consumer left join "Environment" e on e.id=sa."productEnvironment"
 where sa.namespace=$1 and sa.id::text=$2 and sa.application is null and sa."consumerType"='client' and (e."appId"=$3 or sa."productEnvironment" is null)
 and sa.name=c.username and c."customId"=c.username and c."extSource"='kong' and not exists(select from "ServiceAccess" other where other.consumer=c.id and other.id<>sa.id) for update of sa,c`, ns, id, slug).Scan(&name, &external, &consumer)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from "ServiceAccess" where id::text=$1`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from "GatewayConsumer" where id=$1`, consumer); err != nil {
			return err
		}
		return remove(name, external)
	})
}

func (k Keycloak) DeleteAccount(ctx context.Context, pat, resource, name, consumer string) error {
	policies, err := k.Policies(ctx, pat, resource, false)
	if err != nil {
		return err
	}
	for _, p := range policies {
		if p.Name == name && p.ID != "" {
			if err = call(ctx, "DELETE", k.authorizationIssuer()+"/authz/protection/uma-policy/"+url.PathEscape(p.ID), pat, nil, nil); err != nil && err != Status(404) {
				return err
			}
		}
	}
	if err = k.RemoveRegistration(ctx, pat, name); err != nil && err != Status(404) {
		return err
	}
	if err = k.UndoKey(ctx, consumer); err != nil && err != Status(404) {
		return err
	}
	return nil
}
