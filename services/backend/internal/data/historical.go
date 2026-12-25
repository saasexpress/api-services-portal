package data

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"strings"
)

// PersonalAccess includes the service and issuer metadata requested by earlier
// Portal versions. The legacy documents never request credential references.
func (s *Store) PersonalAccess(ctx context.Context, owner, appID string, all bool) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, `select json_build_object('myServiceAccesses',coalesce((
 select json_agg(json_build_object('id',s.id::text,'name',s.name,'active',s.active,'application',json_build_object('name',a.name),
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'flow',e.flow,'product',json_build_object('id',p.id::text,'name',p.name),
 'services',coalesce((select json_agg(json_build_object('id',g.id::text,'name',g.name)) from "GatewayService" g where g.environment=e.id and g.namespace=p.namespace),'[]'),
 'credentialIssuer',case when i.id is not null then json_build_object('id',i.id::text,'name',i.name,'flow',i.flow,'resourceType',i."resourceType") end)) order by s.id)
 from "ServiceAccess" s join "Application" a on a.id=s.application join "Environment" e on e.id=s."productEnvironment"
 join "Product" p on p.id=e.product left join "CredentialIssuer" i on i.id=e."credentialIssuer"
 where a.owner::text=$1 and ($2::text='' or a."appId"=$2)),'[]'),
 'myAccessRequests',coalesce((select json_agg(json_build_object('id',r.id::text,'application',json_build_object('name',a.name),
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'product',json_build_object('id',p.id::text,'name',p.name)),
 'isComplete',r."isComplete",'isApproved',r."isApproved",'isIssued',r."isIssued") order by r.id)
 from "AccessRequest" r join "Application" a on a.id=r.application join "Environment" e on e.id=r."productEnvironment" join "Product" p on p.id=e.product
 where a.owner::text=$1 and r.requestor::text=$1 and ($3 or r."serviceAccess" is null)),'[]'))`, owner, appID, all).Scan(&result)
	return result, err
}

func (s *Store) PendingRequests(ctx context.Context, ns string, issued bool) (json.RawMessage, error) {
	var result json.RawMessage
	query := strings.Replace(pendingSQL, `JOIN "ServiceAccess"`, `LEFT JOIN "ServiceAccess"`, 1)
	err := s.QueryRow(ctx, query+` AND (not $2 or r."isIssued")`, ns, issued).Scan(&result)
	return result, err
}

func (s *Store) AccessConsumer(ctx context.Context, ns, id string) (string, error) {
	var consumer string
	err := s.QueryRow(ctx, `select s.consumer::text from "ServiceAccess" s join "Environment" e on e.id=s."productEnvironment" join "Product" p on p.id=e.product where p.namespace=$1 and s.id::text=$2`, ns, id).Scan(&consumer)
	return consumer, err
}

func (s *Store) LegacyList(ctx context.Context, ns, owner, kind, ref string, first, skip int) (json.RawMessage, error) {
	var result json.RawMessage
	switch kind {
	case "services":
		err := s.QueryRow(ctx, `select json_build_object('allGatewayServicesByNamespace',coalesce(json_agg(json_build_object('id',g.id::text,'name',g.name,'extForeignKey',g."extForeignKey",
 'environment',case when g.environment is not null then json_build_object('id',g.environment::text) end,
 'routes',coalesce((select json_agg(json_build_object('id',r.id::text,'name',r.name,'extForeignKey',r."extForeignKey")) from "GatewayRoute" r where r.service=g.id and r.namespace=$1),'[]')) order by g.id),'[]')) from "GatewayService" g where g.namespace=$1`, ns).Scan(&result)
		return result, err
	case "personal":
		err := s.QueryRow(ctx, `select json_build_object('allAccessRequests',coalesce(json_agg(json_build_object('id',r.id::text,'productEnvironment',json_build_object('approval',e.approval,'credentialIssuer',case when i.id is not null then json_build_object('instruction',i.instruction) end))),'[]'),
 'allTemporaryIdentities',(select coalesce(json_agg(json_build_object('id',id::text,'userId',"userId")),'[]') from "TemporaryIdentity" where "userId"=$1 and id::text=$2))
 from "AccessRequest" r join "Environment" e on e.id=r."productEnvironment" left join "CredentialIssuer" i on i.id=e."credentialIssuer" where r.requestor::text=$1 and r."isComplete" is null`, owner, ref).Scan(&result)
		return result, err
	case "activities":
		err := s.QueryRow(ctx, `select json_build_object('allActivities',coalesce(json_agg(row),'[]')) from (
 select json_build_object('id',a.id::text,'type',a.type,'name',a.name,'action',a.action,'result',a.result,'message',a.message,'context',a.context,'refId',a."refId",'namespace',a.namespace,'extRefId',a."extRefId",'createdAt',a."createdAt_utc",'actor',case when u.id is not null then json_build_object('name',u.name,'username',u.username) end) row
 from "Activity" a left join "User" u on u.id=a.actor where a.namespace=$1 and ($2::text='' or a."refId"=$2) order by a."createdAt_utc" desc,a.id desc limit $3 offset $4) rows`, ns, ref, first, skip).Scan(&result)
		return result, err
	case "access":
		err := s.QueryRow(ctx, `select json_build_object('allServiceAccessesByNamespace',coalesce(json_agg(row),'[]')) from (
 select json_build_object('id',s.id::text,'namespace',s.namespace,'consumer',json_build_object('id',c.id::text,'username',c.username,'aclGroups',c."aclGroups",'customId',c."customId",'tags',c.tags,'updatedAt',c."updatedAt_utc",
 'plugins',coalesce((select json_agg(json_build_object('name',pl.name)) from "GatewayPlugin" pl join "GatewayConsumer_plugins_many" j on j."GatewayPlugin_right_id"=pl.id where j."GatewayConsumer_left_id"=c.id and pl.namespace=$1),'[]')),
 'application',case when a.id is not null then json_build_object('name',a.name,'appId',a."appId") end) row
 from "ServiceAccess" s join "GatewayConsumer" c on c.id=s.consumer left join "Application" a on a.id=s.application left join "Environment" e on e.id=s."productEnvironment" left join "Product" p on p.id=e.product
 where (p.namespace=$1 or (s."productEnvironment" is null and s.namespace=$1)) and c.username not like 'sa-%' order by s."updatedAt_utc" desc,s.id desc limit 200) rows`, ns).Scan(&result)
		return result, err
	}
	return nil, ErrRequest
}

func (s *Store) UpdateEmail(ctx context.Context, u Identity, email string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update "TemporaryIdentity" set email=$1,"updatedAt_utc"=now() where id::text=$2 and "userId"=$3 and sub=$4`, email, u.ID, u.UserID, u.Sub)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrRequest
		}
		tag, err = tx.Exec(ctx, `update "User" set email=$1 where id::text=$2 and username=$3`, email, u.UserID, u.Username)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrRequest
		}
		return err
	})
}

// ReviewRecord is always scoped by the owning product, even if the caller
// supplies a valid request ID belonging to a different gateway.
func (s *Store) ReviewRecord(ctx context.Context, ns, id string) (map[string]any, error) {
	var row map[string]any
	err := s.QueryRow(ctx, `select json_build_object('id',r.id::text,'name',r.name,'isApproved',r."isApproved",'isIssued',r."isIssued",'controls',r.controls,
 'additionalDetails',r."additionalDetails",'createdAt',r."createdAt_utc",'requestor',json_build_object('name',u.name,'username',u.username,'email',u.email),
 'application',json_build_object('name',a.name),'serviceAccess',case when sa.id is not null then json_build_object('id',sa.id::text,
 'consumer',case when c.id is not null then json_build_object('id',c.id::text,'username',c.username) end) end,
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'additionalDetailsToRequest',e."additionalDetailsToRequest",
 'product',json_build_object('name',p.name),'credentialIssuer',case when i.id is not null then json_build_object('availableScopes',i."availableScopes",'clientRoles',i."clientRoles") end))
 from "AccessRequest" r join "Environment" e on e.id=r."productEnvironment" join "Product" p on p.id=e.product
 join "User" u on u.id=r.requestor left join "Application" a on a.id=r.application left join "ServiceAccess" sa on sa.id=r."serviceAccess"
 left join "GatewayConsumer" c on c.id=sa.consumer left join "CredentialIssuer" i on i.id=e."credentialIssuer" where r.id::text=$2 and p.namespace=$1`, ns, id).Scan(&row)
	return row, err
}

func (s *Store) ConsumerEnvironments(ctx context.Context, ns, id string) ([]string, error) {
	rows, err := s.Query(ctx, `select distinct e.id::text from "ServiceAccess" a join "Environment" e on e.id=a."productEnvironment" join "Product" p on p.id=e.product where a.active and p.namespace=$1 and a.consumer::text=$2`, ns, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *Store) ConsumerAuth(ctx context.Context, ns, env, username string) (ManagedClient, error) {
	var c ManagedClient
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var raw string
		if err := tx.QueryRow(ctx, `select a."credentialReference" from "ServiceAccess" a join "GatewayConsumer" c on c.id=a.consumer join "Environment" e on e.id=a."productEnvironment" join "Product" p on p.id=e.product where a.active and p.namespace=$1 and e.id::text=$2 and c.username=$3 and e.flow='client-credentials' and a."consumerType"='client'`, ns, env, username).Scan(&raw); err != nil {
			return err
		}
		var err error
		c, err = loadClient(ctx, tx, env, raw)
		if err != nil {
			return err
		}
		if c.ClientID != username {
			return ErrRequest
		}
		return nil
	})
	return c, err
}
