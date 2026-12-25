WITH owned AS (
 SELECT s.id,s.application,s.consumer,s."productEnvironment",c.username,c."aclGroups"::jsonb groups
 FROM "ServiceAccess" s JOIN "GatewayConsumer" c ON s.consumer=c.id
 JOIN "Environment" e ON e.id=s."productEnvironment" JOIN "Product" p ON p.id=e.product
 WHERE c.id::text=$2 AND c."extSource"='kong' AND p.namespace=$1
), client AS (SELECT * FROM owned ORDER BY id LIMIT 1)
SELECT json_build_object(
 'allConsumerGroupLabels',array(SELECT DISTINCT name FROM "Label" WHERE namespace=$1 ORDER BY name),
 'getNamespaceConsumerAccess',json_build_object(
 'consumer',json_build_object('id',c.consumer::text,'username',c.username),
 'application',case when a.id is not null then json_build_object('name',a.name,'description',a.description) end,
 'owner',case when u.id is not null then json_build_object('name',u.name,'providerUsername',u."providerUsername",'username',u.username,'email',u.email) end,
 'labels',coalesce((SELECT json_agg(json_build_object('labelGroup',l.name,'values',l.value::json) ORDER BY l.name)
 FROM "Label" l WHERE l.namespace=$1 AND l.consumer=c.consumer),'[]'),
 'prodEnvAccess',(SELECT json_agg(json_build_object('productName',p.name,
 'environment',json_build_object('flow',e.flow,'id',e.id::text,'name',e.name,'additionalDetailsToRequest',e."additionalDetailsToRequest"),
 'plugins',coalesce((SELECT json_agg(json_build_object('name',gp.name)) FROM "GatewayPlugin" gp JOIN "GatewayConsumer_plugins_many" j ON j."GatewayPlugin_right_id"=gp.id
 LEFT JOIN "GatewayRoute" gr ON gr.id=gp.route JOIN "GatewayService" gs ON gs.id=coalesce(gp.service,gr.service)
 WHERE j."GatewayConsumer_left_id"=c.consumer AND gs.environment=e.id AND gs.namespace=$1),'[]'),
 'revocable',e.flow IN ('kong-api-key-acl','kong-acl-only'),'serviceAccessId',s.id::text,
 'authorization',case when e.flow='client-credentials' then json_build_object('defaultClientScopes',coalesce(r.controls::json->'defaultClientScopes','[]')) end,
 'request',case when r.id is not null then json_build_object('name',r.name,'isIssued',r."isIssued",'isApproved',r."isApproved",'isComplete',r."isComplete",'additionalDetails',r."additionalDetails") end,
 'requestApprover',case when r."isApproved" then json_build_object('name',reviewer.name) end) ORDER BY e.id)
 FROM "Environment" e JOIN "Product" p ON p.id=e.product LEFT JOIN owned s ON s."productEnvironment"=e.id
 LEFT JOIN "AccessRequest" r ON r."serviceAccess"=s.id LEFT JOIN "User" reviewer ON reviewer.id=r."updatedBy"
 WHERE p.namespace=$1 AND (s.id IS NOT NULL OR c.groups ? e."appId"))))
FROM client c LEFT JOIN "Application" a ON a.id=c.application LEFT JOIN "User" u ON u.id=a.owner
