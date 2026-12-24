SELECT json_build_object('id',d.id::text,'name',d.name,'title',d.title,'notes',d.notes,
 'sector',d.sector,'license_title',d.license_title,'view_audience',d.view_audience,
 'security_class',d.security_class,'record_publish_date',d.record_publish_date,'tags',d.tags,
 'isInCatalog',d."isInCatalog",
 'organization',case when o.id is not null then json_build_object('name',o.name,'title',o.title) end,
 'organizationUnit',case when u.id is not null then json_build_object('name',u.name,'title',u.title) end),
 json_build_object('id',p.id::text,'name',p.name,'environments',
  coalesce((SELECT json_agg(json_build_object('name',e.name,'active',e.active,'flow',e.flow,
   'services',case when $3::text<>'' and $1<>'' then array(select s.name from "GatewayService" s where s.environment=e.id and s.namespace=p.namespace order by s.id) end,
   'serviceKeys',case when $1::text<>'' then array(select s."extForeignKey" from "GatewayService" s where s.environment=e.id and s.namespace=p.namespace and s."extSource"='kong') end,
   'anonymous',case when $1::text<>'' then (
     SELECT bool_or(gp.name IN ('key-auth','jwt-keycloak') AND coalesce(gp.config::jsonb->>'anonymous','') NOT IN ('','false','0'))
     FROM "GatewayService" s
     JOIN LATERAL (
       SELECT "GatewayPlugin_right_id" AS id FROM "GatewayService_plugins_many" j WHERE j."GatewayService_left_id"=s.id
       UNION ALL
       SELECT "GatewayPlugin_right_id" FROM "GatewayRoute" r JOIN "GatewayRoute_plugins_many" j ON j."GatewayRoute_left_id"=r.id WHERE r.service=s.id
     ) linked ON true JOIN "GatewayPlugin" gp ON gp.id=linked.id
     WHERE s.environment=e.id
   ) end,
   'twoTieredHidden',case when $1::text<>'' and not $2 then exists(
     SELECT FROM "GatewayService" s JOIN "GatewayService_plugins_many" j ON j."GatewayService_left_id"=s.id
     JOIN "GatewayPlugin" gp ON gp.id=j."GatewayPlugin_right_id"
     WHERE s.environment=e.id AND gp.tags::jsonb ? 'aps.two-tiered-hidden'
   ) end) ORDER BY e.id) FROM "Environment" e WHERE e.product=p.id),'[]'::json))
FROM "Product" p JOIN "Dataset" d ON p.dataset=d.id
LEFT JOIN "Organization" o ON o.id=d.organization
LEFT JOIN "OrganizationUnit" u ON u.id=d."organizationUnit"
WHERE ($1::text='' OR d.id::text=$1)
AND (($3::text<>'' AND p.namespace=$3) OR ($3='' AND (($2 AND $1::text<>'') OR EXISTS(SELECT FROM "Environment" active WHERE active.product=p.id AND active.active))))
ORDER BY p.id
