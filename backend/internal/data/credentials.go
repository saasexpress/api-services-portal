package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
)

type PendingKey struct {
	ClientID, Application, Owner, Flow, Namespace, Group string
	Automatic                                            bool
	Config                                               Registration
	Controls                                             ClientControls
}
type IssuedKey struct {
	Consumer, KeyID, Secret string
	Tags                    []string
	Reference               json.RawMessage
}

func (k Keycloak) IssueKey(ctx context.Context, clientID string, tags []string) (IssuedKey, error) {
	var consumer struct{ ID string }
	err := call(ctx, "POST", k.Kong+"/consumers", "", map[string]any{"username": clientID, "custom_id": clientID, "tags": tags}, &consumer)
	if err != nil {
		return IssuedKey{}, err
	}
	if consumer.ID == "" {
		return IssuedKey{}, errors.New("missing consumer ID")
	}
	var key struct{ ID, Key string }
	err = call(ctx, "POST", k.Kong+"/consumers/"+url.PathEscape(consumer.ID)+"/key-auth", "", struct{}{}, &key)
	if err == nil && (key.Key == "" || key.ID == "") {
		err = errors.New("missing key")
	}
	return IssuedKey{consumer.ID, key.ID, key.Key, tags, nil}, err
}

func (k Keycloak) UndoKey(ctx context.Context, consumer string) error {
	return call(ctx, "DELETE", k.Kong+"/consumers/"+url.PathEscape(consumer), "", nil, nil)
}

// Lock the request through issuance. Only the Kong key ID is persisted locally.
func (s *Store) Collect(ctx context.Context, owner, id string, issue func(PendingKey) (IssuedKey, error)) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var p PendingKey
		var env, controls, app string
		err := tx.QueryRow(ctx, `select e."appId"||'-'||a."appId",a.name,coalesce(u.name,''),e.flow,e.id::text,r.controls,product.namespace,e."appId",not e.approval,a.id::text
 from "AccessRequest" r join "Application" a on a.id=r.application join "User" u on u.id=a.owner
 join "Environment" e on e.id=r."productEnvironment" join "Product" product on product.id=e.product
 where r.id::text=$2 and r.requestor::text=$1 and a.owner=r.requestor and e.active
 and (e."credentialIssuer" is null or e.flow='client-credentials') and r."serviceAccess" is null and not r."isApproved" and not r."isIssued" and not r."isComplete"
 for update of r,e,a`, owner, id).Scan(&p.ClientID, &p.Application, &p.Owner, &p.Flow, &env, &controls, &p.Namespace, &p.Group, &p.Automatic, &app)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		if p.Flow == "client-credentials" {
			p.Config, err = registration(ctx, tx, env)
			if err != nil {
				return err
			}
			if json.Unmarshal([]byte(controls), &p.Controls) != nil {
				return ErrRequest
			}
		}
		key, err := issue(p)
		if err != nil {
			return err
		}
		access, err := persistCredential(ctx, tx, p, key, env, app)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update "AccessRequest" set "serviceAccess"=$2,credential='NEW',"isApproved"=$3,"isComplete"=$3,"isIssued"=$3,"updatedAt_utc"=now(),"updatedBy"=requestor where id::text=$1`, id, access, p.Automatic)
		if err != nil {
			return err
		}
		return accessEvent(ctx, tx, id, "collect", "{actor} collected credentials for {consumer}")
	})
}

func persistCredential(ctx context.Context, tx pgx.Tx, p PendingKey, key IssuedKey, env, id string) (int, error) {
	var err error
	var consumer, access int
	tags, _ := json.Marshal(key.Tags)
	groups := "[]"
	if p.Automatic && p.Flow == "kong-api-key-acl" {
		b, _ := json.Marshal([]string{p.Group})
		groups = string(b)
	}
	err = tx.QueryRow(ctx, `insert into "GatewayConsumer"(username,"customId","extSource","extForeignKey","extRecordHash",tags,"aclGroups","createdAt_utc","updatedAt_utc")
 values($1,$1,'kong',$2,'',$3,$4,now(),now()) returning id`, p.ClientID, key.Consumer, string(tags), groups).Scan(&consumer)
	if err != nil {
		return 0, err
	}
	ref, _ := json.Marshal(map[string]string{"clientId": p.ClientID, "keyAuthPK": key.KeyID})
	if p.Flow == "client-credentials" {
		ref = key.Reference
	}
	err = tx.QueryRow(ctx, `insert into "ServiceAccess"(name,active,"aclEnabled","consumerType","credentialReference","clientRoles",consumer,"productEnvironment",application,"createdAt_utc","updatedAt_utc")
values($2,$6,$5,'client',$3,'[]',$4,$7::text::int,$1::text::int,now(),now()) returning id`, id, p.ClientID, string(ref), consumer, p.Flow == "kong-api-key-acl", p.Automatic, env).Scan(&access)
	return access, err
}
