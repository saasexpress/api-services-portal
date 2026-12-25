package data

import (
	"context"

	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/url"
)

type IssueInput struct {
	NewID            string `json:"-"`
	EnvironmentAppID string
	Application      struct{ AppID, Name, Description string }
	Labels           map[string]string
	Controls         ClientControls
}

var ErrDuplicateGrant = errors.New("application already has access to this environment")

func (s *Store) IssueGateway(ctx context.Context, ns, actor string, in IssueInput, issue func(PendingKey) (IssuedKey, error)) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		p := PendingKey{Automatic: true, Namespace: ns, Group: in.EnvironmentAppID, Controls: in.Controls}
		var env, app, appID string
		err := tx.QueryRow(ctx, `select e.id::text,e.flow from "Environment" e join "Product" p on p.id=e.product where e."appId"=$1 and p.namespace=$2 for share of e,p`, p.Group, ns).Scan(&env, &p.Flow)
		if err != nil {
			return err
		}
		if p.Flow == "client-credentials" {
			p.Config, err = registration(ctx, tx, env)
			if err != nil {
				return err
			}
		} else if p.Controls != (ClientControls{}) {
			return ErrRequest
		}
		a := in.Application
		if a.AppID != "" {
			err = tx.QueryRow(ctx, `select id::text,name,"appId" from "Application" where namespace=$1 and owner is null and "appId"=$2 for update`, ns, a.AppID).Scan(&app, &p.Application, &appID)
		} else {
			err = tx.QueryRow(ctx, `insert into "Application"(namespace,"appId",name,description,"createdAt_utc","updatedAt_utc") values($1,$2,$3,$4,now(),now()) returning id::text,name,"appId"`, ns, in.NewID, a.Name, a.Description).Scan(&app, &p.Application, &appID)
		}
		if err != nil {
			return err
		}
		p.ClientID = p.Group + "-" + appID
		var exists bool
		if err = tx.QueryRow(ctx, `select exists(select from "ServiceAccess" where application::text=$1 and "productEnvironment"::text=$2)`, app, env).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrDuplicateGrant
		}
		key, err := issue(p)
		if err != nil {
			return err
		}
		id, err := persistCredential(ctx, tx, p, key, env, app)
		if err != nil {
			return err
		}
		for k, v := range in.Labels {
			value, _ := json.Marshal([]string{v})
			if _, err = tx.Exec(ctx, `insert into "Label"(namespace,consumer,name,value) select $1,consumer,$2,$3 from "ServiceAccess" where id=$4`, ns, k, string(value), id); err != nil {
				return err
			}
		}
		return issuanceEvent(ctx, tx, id, actor, "issued")
	})
}
func issuanceEvent(ctx context.Context, tx pgx.Tx, id int, actor, action string) error {
	_, err := tx.Exec(ctx, `insert into "Activity"(type,name,action,result,message,context,"refId",namespace,"filterKey1","filterKey2","createdAt_utc","updatedAt_utc")
select 'ServiceAccess',s.name,$3::text,'success', $2::text||' '||$3||' credential for '||s.name,
json_build_object('message','{actor} {action} {entity} for {application} ({consumer}) to access {product} {environment}','params',json_build_object('actor',$2::text,'action',$3::text,'entity','credential','application',a.name,'consumer',s.name,'product',p.name,'environment',e.name))::text,s.id::text,p.namespace,'consumer:'||s.name,'actor:'||$2,now(),now()
from "ServiceAccess" s join "Application" a on a.id=s.application join "Environment" e on e.id=s."productEnvironment" join "Product" p on p.id=e.product where s.id=$1`, id, actor, action)
	return err
}
func (s *Store) RotateGateway(ctx context.Context, ns, actor, client string, apply func(Rotation) (string, error)) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var r Rotation
		var env, raw string
		var id int
		err := tx.QueryRow(ctx, `select s.id,e.id::text,e.flow,c."extForeignKey",c."customId",s."credentialReference"
from "ServiceAccess" s join "Application" a on a.id=s.application join "GatewayConsumer" c on c.id=s.consumer join "Environment" e on e.id=s."productEnvironment" join "Product" p on p.id=e.product
where a.namespace=$1 and p.namespace=$1 and a.owner is null and s.active and s."consumerType"='client' and c."extSource"='kong' and c."customId"=$2 and c.username=$2 and e."appId"||'-'||a."appId"=$2 for update of s,a,c`, ns, client).Scan(&id, &env, &r.Flow, &r.Consumer, &r.ClientID, &raw)
		if err != nil {
			return err
		}
		var ref map[string]string
		if json.Unmarshal([]byte(raw), &ref) != nil || ref["clientId"] != client {
			return ErrRequest
		}
		r.KeyID = ref["keyAuthPK"]
		if r.Flow == "client-credentials" {
			r.Client, err = loadClient(ctx, tx, env, raw)
			if err != nil {
				return err
			}
		}
		if err = issuanceEvent(ctx, tx, id, actor, "regenerated"); err != nil {
			return err
		}
		public, err := apply(r)
		if err != nil {
			return err
		}
		if public != "" {
			ref["clientCertificate"] = public
		}
		b, _ := json.Marshal(ref)
		_, err = tx.Exec(ctx, `update "ServiceAccess" set "credentialReference"=$2,"updatedAt_utc"=now() where id=$1`, id, string(b))
		return err
	})
}
func (k Keycloak) RotateSigningKey(ctx context.Context, c ManagedClient, public string) error {
	return k.updateSigningKey(ctx, c, ClientControls{ClientCertificate: public}, true)
}
func (k Keycloak) SetJWT(ctx context.Context, c ManagedClient, controls ClientControls) error {
	return k.updateSigningKey(ctx, c, controls, false)
}
func (k Keycloak) updateSigningKey(ctx context.Context, c ManagedClient, controls ClientControls, generated bool) error {
	tok, err := k.RegistrationToken(ctx, c.Registration)
	if err != nil {
		return err
	}
	uri := k.admin() + "/clients/" + url.PathEscape(c.ID)
	var before struct {
		ClientID, ClientAuthenticatorType string
		Attributes                        map[string]string
	}
	if err = call(ctx, "GET", uri, tok, nil, &before); err != nil {
		return err
	}
	if before.ClientID != c.ClientID || before.ClientAuthenticatorType != "client-jwt" || before.Attributes == nil || generated && before.Attributes["jwt.credential.public.key"] == "" {
		return ErrRequest
	}
	if controls.JWKSURL != "" {
		delete(before.Attributes, "jwt.credential.public.key")
		before.Attributes["jwks.url"] = controls.JWKSURL
		before.Attributes["use.jwks.url"] = "true"
	} else {
		delete(before.Attributes, "jwks.url")
		before.Attributes["use.jwks.url"] = "false"
		before.Attributes["jwt.credential.public.key"] = controls.ClientCertificate
	}
	return call(ctx, "PUT", uri, tok, map[string]any{"attributes": before.Attributes}, nil)
}
