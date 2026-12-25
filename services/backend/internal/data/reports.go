package data

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s *Store) ConsumerReport(ctx context.Context, ns string, requests bool) ([]map[string]any, error) {
	query := `select json_strip_nulls(json_build_object('namespace',$1::text,'prod_name',p.name,'prod_env_name',e.name,'prod_env_app_id',e."appId",'prod_env_flow',e.flow,
 'prod_env_issuer',i.name,'consumer_username',c.username,'consumer_updated',c."updatedAt_utc",'idp_client_id',coalesce(c."customId",''),
 'app_name',a.name,'app_id',a."appId",'app_owner',u.username,'app_owner_name',u.name,'app_owner_email',u.email,
 'perm_acl',case when s."aclEnabled" then coalesce(e."appId",'') else '' end,'perm_scope','','perm_role',coalesce(nullif(s."clientRoles",'[]'),'')))
 from "ServiceAccess" s join "GatewayConsumer" c on c.id=s.consumer left join "Environment" e on e.id=s."productEnvironment"
 left join "Product" p on p.id=e.product left join "CredentialIssuer" i on i.id=e."credentialIssuer"
 left join "Application" a on a.id=s.application left join "User" u on u.id=a.owner
 where p.namespace=$1 or (s.namespace=$1 and s."productEnvironment" is null) order by s.id`
	if requests {
		query = `select json_strip_nulls(json_build_object('namespace',p.namespace,'prod_name',p.name,'prod_env_name',e.name,'prod_env_app_id',e."appId",'prod_env_flow',e.flow,
 'app_name',a.name,'app_id',a."appId",'requestor',u.name,'requestor_email',u.email,'req_created',to_char(r."createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
 'req_reviewer','','req_result',case when r."isComplete" is not true then 'Pending' when r."isApproved" then 'Approved' else 'Rejected' end,'consumer_username',c.username))
 from "AccessRequest" r join "Environment" e on e.id=r."productEnvironment" join "Product" p on p.id=e.product
 left join "Application" a on a.id=r.application left join "User" u on u.id=r.requestor
 left join "ServiceAccess" s on s.id=r."serviceAccess" left join "GatewayConsumer" c on c.id=s.consumer where p.namespace=$1 order by r.id`
	}
	rows, err := s.Query(ctx, query, ns)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}

// ServiceReportRows restricts every join to the requested gateway. Configuration
// values can carry credentials, so export only the plugin names.
func (s *Store) ServiceReportRows(ctx context.Context, ns string) ([]map[string]any, error) {
	rows, err := s.Query(ctx, `with totals as (
 select m.service,sum((v->>1)::numeric) total from "Metric" m cross join lateral jsonb_array_elements(m.values::jsonb) v
 where m.namespace=$1 and m.day>=(current_date-29)::text and m.day<=current_date::text group by m.service
 )
 select json_build_object('namespace',g.namespace,'service_name',g.name,'prod_name',p.name,'prod_env_name',e.name,
 'day_30_total',coalesce(t.total,0),'route_name',r.name,'plugin_name',pl.name,'consumer_username',c.username)
 from "GatewayService" g left join totals t on t.service=g.id
 left join "Environment" e on e.id=g.environment left join "Product" p on p.id=e.product and p.namespace=g.namespace
 left join "GatewayRoute" r on r.service=g.id and r.namespace=g.namespace
 left join "GatewayPlugin" pl on (pl.route=r.id or pl.service=g.id) and pl.namespace=g.namespace
 left join "GatewayConsumer_plugins_many" j on j."GatewayPlugin_right_id"=pl.id
 left join "GatewayConsumer" c on c.id=j."GatewayConsumer_left_id"
 where g.namespace=$1 order by g.id,r.id,pl.id,c.id`, ns)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}
