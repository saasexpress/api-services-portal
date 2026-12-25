package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
)

type Rotation struct {
	Flow, Consumer, ClientID, KeyID string
	Client                          ManagedClient
}

func (s *Store) Rotate(ctx context.Context, uid, id string, apply func(Rotation) error) error {
	return s.rotateOwned(ctx, uid, id, nil, apply)
}

func (s *Store) UpdateJWT(ctx context.Context, uid, id string, controls ClientControls, apply func(Rotation) error) error {
	return s.rotateOwned(ctx, uid, id, &controls, apply)
}
func (s *Store) rotateOwned(ctx context.Context, uid, id string, controls *ClientControls, apply func(Rotation) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var r Rotation
		var env, raw, ns, actor string
		err := tx.QueryRow(ctx, `select e.id::text,e.flow,c."extForeignKey",c."customId",sa."credentialReference",p.namespace,coalesce(u.name,u.username)
 from "ServiceAccess" sa join "Application" a on a.id=sa.application join "User" u on u.id=a.owner
 join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product join "GatewayConsumer" c on c.id=sa.consumer
 where sa.id::text=$2 and a.owner::text=$1 and sa.active and e.active and sa."consumerType"='client' and c."extSource"='kong' and c."customId"=e."appId"||'-'||a."appId" and not (coalesce(c.tags,'[]')::jsonb ? 'sdx') for update of sa,a,e,c`, uid, id).Scan(&env, &r.Flow, &r.Consumer, &r.ClientID, &raw, &ns, &actor)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		var ref map[string]string
		if json.Unmarshal([]byte(raw), &ref) != nil || ref["clientId"] != r.ClientID {
			return ErrRequest
		}
		if r.Flow == "client-credentials" {
			r.Client, err = loadClient(ctx, tx, env, raw)
			if err != nil {
				return err
			}
		} else {
			r.KeyID = ref["keyAuthPK"]
			if r.KeyID == "" {
				return ErrRequest
			}
		}
		if _, err = tx.Exec(ctx, `update "ServiceAccess" set "updatedAt_utc"=now() where id::text=$1`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `insert into "Activity"(type,name,action,result,message,context,"refId",namespace,"filterKey1","filterKey2",actor,"createdAt_utc","updatedAt_utc")
 values('ServiceAccess',$1,'regenerate','success',$2::text||' regenerated credential for '||$1::text,json_build_object('message','{actor} regenerated credential for {consumer}','params',json_build_object('actor',$2::text,'consumer',$1::text))::text,$3,$4,'consumer:'||$1,'actor:'||$2,$5::text::int,now(),now())`, r.ClientID, actor, id, ns, uid); err != nil {
			return err
		}
		if controls != nil {
			if r.Flow != "client-credentials" || r.Client.Authenticator != "client-jwt-jwks-url" {
				return ErrRequest
			}
			delete(ref, "clientCertificate")
			delete(ref, "jwksUrl")
			if controls.JWKSURL != "" {
				ref["jwksUrl"] = controls.JWKSURL
			} else {
				ref["clientCertificate"] = controls.ClientCertificate
			}
			encoded, err := json.Marshal(ref)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `update "ServiceAccess" set "credentialReference"=$2 where id::text=$1`, id, string(encoded)); err != nil {
				return err
			}
		}
		return apply(r)
	})
}
func (k Keycloak) RotateKey(ctx context.Context, r Rotation, secret string) error {
	if r.Consumer == "" || r.KeyID == "" {
		return ErrRequest
	}
	return call(ctx, "PATCH", k.Kong+"/consumers/"+url.PathEscape(r.Consumer)+"/key-auth/"+url.PathEscape(r.KeyID), "", map[string]string{"key": secret}, nil)
}
func (k Keycloak) RotateSecret(ctx context.Context, c ManagedClient) (string, error) {
	token, err := k.RegistrationToken(ctx, c.Registration)
	if err != nil {
		return "", err
	}
	var response struct{ Value string }
	err = call(ctx, "POST", k.admin()+"/clients/"+url.PathEscape(c.ID)+"/client-secret", token, nil, &response)
	if err == nil && response.Value == "" {
		return "", errors.New("missing rotated client secret")
	}
	return response.Value, err
}
func (s *Store) CancelRequest(ctx context.Context, uid, id string) error {
	tag, err := s.Exec(ctx, `delete from "AccessRequest" r using "Application" a where r.application=a.id and a.owner=r.requestor and a.owner::text=$1 and r.id::text=$2 and r."serviceAccess" is null and not r."isIssued"`, uid, id)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrRequest
	}
	return err
}
