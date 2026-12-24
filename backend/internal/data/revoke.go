package data

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Remove only the primary app-owned consumer. A shared consumer or one with
// secondary grants must be detached separately before it can be removed.
func (s *Store) Revoke(ctx context.Context, ns, id string, reject bool, remove func(string, *ManagedClient) error) error {
	return s.revoke(ctx, ns, id, reject, "", remove)
}
func (s *Store) CancelAccess(ctx context.Context, owner, id string, remove func(string, *ManagedClient) error) error {
	return s.revoke(ctx, "", id, false, owner, remove)
}
func (s *Store) revoke(ctx context.Context, ns, id string, reject bool, owner string, remove func(string, *ManagedClient) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		return revokeGrant(ctx, tx, ns, id, reject, owner, remove)
	})
}
func revokeGrant(ctx context.Context, tx pgx.Tx, ns, id string, reject bool, owner string, remove func(string, *ManagedClient) error) error {
	var consumer, service, request, app int
	var external, flow, env, reference string
	err := tx.QueryRow(ctx, `select c.id,sa.id,coalesce(r.id,0),a.id,c."extForeignKey",e.flow,e.id::text,sa."credentialReference",p.namespace
 from "GatewayConsumer" c join "ServiceAccess" sa on sa.consumer=c.id left join "AccessRequest" r on r."serviceAccess"=sa.id
 join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product join "Application" a on a.id=sa.application
 where (case when $4::text<>'' then a.owner::text=$4 and r.requestor=a.owner and sa.id::text=$2 else p.namespace=$1 and (case when $3 then r.id else c.id end)::text=$2 end)
 and (case when $4<>'' then true when $3 then not r."isComplete" and not r."isApproved" and not sa.active else sa.active and (r."isApproved" or (r.id is null and a.owner is null and a.namespace=p.namespace)) end)
 and c."extSource"='kong' and c.username=e."appId"||'-'||a."appId" and c."customId"=c.username and sa."consumerType"='client'
 and e.flow in ('kong-api-key-acl','kong-api-key-only','client-credentials') and not (coalesce(c.tags,'[]')::jsonb ? 'sdx')
 and not exists(select from "ServiceAccess" other where other.consumer=c.id and other.id<>sa.id)
 and not exists(select from jsonb_array_elements_text(coalesce(c."aclGroups",'[]')::jsonb) g where g.value<>e."appId")
 for update of c,sa,a,e,p`, ns, id, reject, owner).Scan(&consumer, &service, &request, &app, &external, &flow, &env, &reference, &ns)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRequest
	}
	if err != nil {
		return err
	}
	var client *ManagedClient
	if flow == "client-credentials" {
		c, err := loadClient(ctx, tx, env, reference)
		if err != nil {
			return err
		}
		client = &c
	}
	query := `delete from "AccessRequest" where id=$1`
	if reject {
		query = `update "AccessRequest" set "serviceAccess"=null,"isComplete"=true,"isApproved"=false,"updatedAt_utc"=now() where id=$1`
	}
	if _, err = tx.Exec(ctx, query, request); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `delete from "Label" where consumer=$1 and namespace=$2`, consumer, ns); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `delete from "ServiceAccess" where id=$1`, service); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `delete from "GatewayConsumer" where id=$1`, consumer); err != nil {
		return err
	}
	if request == 0 {
		if _, err = tx.Exec(ctx, `delete from "Application" where id=$1 and owner is null and namespace=$2 and not exists(select from "ServiceAccess" where application=$1) and not exists(select from "AccessRequest" where application=$1)`, app, ns); err != nil {
			return err
		}
	}
	return remove(external, client)
}

func (s *Store) LinkConsumer(ctx context.Context, ns, name, external string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int
		err := tx.QueryRow(ctx, `insert into "GatewayConsumer"(username,"extSource","extForeignKey","extRecordHash",tags,"aclGroups","createdAt_utc","updatedAt_utc")
 values($1,'kong',$2,'','[]','[]',now(),now()) returning id`, name, external).Scan(&id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into "ServiceAccess"(name,namespace,active,"aclEnabled","consumerType","credentialReference","clientRoles",consumer,"createdAt_utc","updatedAt_utc")
 values($1,$2,true,false,'user','{}','[]',$3,now(),now())`, name+" access to "+ns, ns, id)
		return err
	})
}
func (k Keycloak) NewNamedConsumer(ctx context.Context, name string) (string, error) {
	var c Ref
	err := call(ctx, "POST", k.Kong+"/consumers", "", map[string]any{"username": name}, &c)
	if err == nil && c.ID == "" {
		return "", ErrRequest
	}
	return c.ID, err
}

// Linking an already visible consumer is idempotent. A matching username in
// a different namespace must never grant access to that consumer.
func (s *Store) HasConsumer(ctx context.Context, ns, name string) (bool, error) {
	var found bool
	err := s.QueryRow(ctx, `select exists(select from "GatewayConsumer" c join "ServiceAccess" a on a.consumer=c.id
 left join "Environment" e on e.id=a."productEnvironment" left join "Product" p on p.id=e.product
 where c.username=$2 and c."extSource"='kong' and a.active and not(coalesce(c.tags,'[]')::jsonb ? 'sdx')
 and (p.namespace=$1 or (a.namespace=$1 and a."productEnvironment" is null)))`, ns, name).Scan(&found)
	return found, err
}
