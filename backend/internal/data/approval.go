package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
)

type Label struct {
	Group  string   `json:"labelGroup"`
	Values []string `json:"values"`
}

type Approval struct{ ID, Controls, Labels string }

func (k Keycloak) AddACL(ctx context.Context, ns, consumer, group string) (string, error) {
	var acl Ref
	endpoint := k.Kong + "/consumers/" + url.PathEscape(consumer) + "/acls"
	err := call(ctx, "POST", endpoint, "", map[string]any{"group": group, "tags": []string{"ns." + ns}}, &acl)
	if err != nil {
		return "", err
	}
	if acl.ID == "" {
		return "", errors.New("missing ACL identifier")
	}
	return endpoint + "/" + url.PathEscape(acl.ID), nil
}

func (k Keycloak) RemoveACL(ctx context.Context, endpoint string) error {
	return call(ctx, "DELETE", endpoint, "", nil, nil)
}

func (s *Store) Approve(ctx context.Context, ns, user string, req Approval, labels []Label, enable func(string, string, string, *ManagedClient) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var service, consumer int
		var external, group, flow, env, reference string
		err := tx.QueryRow(ctx, `select s.id,c.id,c."extForeignKey",e."appId",e.flow,e.id::text,s."credentialReference"
 from "AccessRequest" r join "ServiceAccess" s on s.id=r."serviceAccess" and s.application=r.application and s."productEnvironment"=r."productEnvironment"
 join "GatewayConsumer" c on c.id=s.consumer join "Environment" e on e.id=s."productEnvironment"
 join "Product" p on p.id=e.product
 where p.namespace=$1 and r.id::text=$2 and not s.active and e.active and e.approval
 and ((e.flow='kong-api-key-acl' and s."aclEnabled") or (e.flow in ('client-credentials','kong-api-key-only') and not s."aclEnabled")) and c."extSource"='kong' and not r."isComplete" and not r."isApproved" and not r."isIssued"
 for update of r,s,c,e,p`, ns, req.ID).Scan(&service, &consumer, &external, &group, &flow, &env, &reference)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		for _, label := range labels {
			values, _ := json.Marshal(label.Values)
			if _, err = tx.Exec(ctx, `insert into "Label"(namespace,consumer,name,value) values($1,$2,$3,$4)`, ns, consumer, label.Group, string(values)); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `update "AccessRequest" set "isComplete"=true,"isApproved"=true,"isIssued"=true,controls=$2,labels=$3,"updatedBy"=$4::text::int,"updatedAt_utc"=now() where id::text=$1`, req.ID, req.Controls, req.Labels, user); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `update "ServiceAccess" set active=true,"updatedAt_utc"=now() where id=$1`, service); err != nil {
			return err
		}
		if err = accessEvent(ctx, tx, req.ID, "approve", "{actor} approved access for {consumer}"); err != nil {
			return err
		}
		if flow == "client-credentials" {
			c, err := loadClient(ctx, tx, env, reference)
			if err != nil {
				return err
			}
			return enable(external, group, env, &c)
		}
		if flow == "kong-api-key-only" {
			return enable(external, "", env, nil)
		}
		if _, err = tx.Exec(ctx, `update "GatewayConsumer" set "aclGroups"=(coalesce("aclGroups"::jsonb,'[]')||jsonb_build_array($2::text))::text,"updatedAt_utc"=now() where id=$1`, consumer, group); err != nil {
			return err
		}
		return enable(external, group, env, nil)
	})
}

func (s *Store) ReviewDetails(ctx context.Context, ns, id, doc string) (json.RawMessage, error) {
	sql := `select json_build_object('AccessRequest',json_build_object('productEnvironment',json_build_object('credentialIssuer',
 case when i.id is not null then json_build_object('availableScopes',i."availableScopes",'clientRoles',i."clientRoles") end)))
 from "AccessRequest" r join "Environment" e on e.id=r."productEnvironment" join "Product" p on p.id=e.product
 left join "CredentialIssuer" i on i.id=e."credentialIssuer" where r.id::text=$2 and p.namespace=$1`
	if doc == "498abc" {
		sql = `select json_build_object('allGatewayServicesByNamespace',coalesce(json_agg(json_build_object('id',s.id::text,'name',s.name,'extForeignKey',s."extForeignKey",
 'routes',coalesce((select json_agg(json_build_object('id',r.id::text,'name',r.name,'extForeignKey',r."extForeignKey")) from "GatewayRoute" r where r.service=s.id),'[]'))),'[]'))
 from "GatewayService" s where s.namespace=$1 and s.environment::text=$2`
	}
	var result json.RawMessage
	err := s.QueryRow(ctx, sql, ns, id).Scan(&result)
	return result, err
}
