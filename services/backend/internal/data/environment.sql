SELECT json_build_object('id',e.id::text,'name',e.name,'appId',e."appId",'flow',e.flow,'active',e.active,'approval',e.approval,
 'additionalDetailsToRequest',e."additionalDetailsToRequest",
 'legal',case when l.id is not null then json_build_object('id',l.id::text,'title',l.title,'reference',l.reference) end,
 'credentialIssuer',case when e."credentialIssuer" is not null then json_build_object('id',e."credentialIssuer"::text) end,
 'product',json_build_object('name',p.name,'namespace',p.namespace,'organization',case when o.id is not null then json_build_object('name',o.name) end,
 'environments',(select json_agg(json_build_object('name',en.name,'id',en.id::text) order by en.id) from "Environment" en where en.product=p.id)),
 'services',coalesce((select json_agg(json_build_object('id',s.id::text,'name',s.name,'updatedAt',to_char(s."updatedAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')) order by s.id)
 from "GatewayService" s where s.environment=e.id and s.namespace=p.namespace),'[]'))
FROM "Environment" e JOIN "Product" p ON p.id=e.product LEFT JOIN "Legal" l ON l.id=e.legal
LEFT JOIN "Organization" o ON o.id=p.organization WHERE p.namespace=$1 AND e.id=$2::text::integer
