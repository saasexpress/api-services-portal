SELECT coalesce(json_agg(json_build_object(
 'id',p.id::text,'name',p.name,'description',p.description,
 'organization',case when o.id is not null then json_build_object('id',o.id::text,'title',o.title) end,
 'organizationUnit',case when u.id is not null then json_build_object('id',u.id::text,'title',u.title) end,
 'dataset',case when d.id is not null then json_build_object('id',d.id::text,'name',d.name,'title',d.title,'notes',d.notes,'sector',d.sector,'license_title',d.license_title) end,
 'environments',coalesce((select json_agg(json_build_object('id',e.id::text,'name',e.name,'active',e.active,'flow',e.flow,
 'credentialIssuer',case when i.id is not null then json_build_object('name',i.name) end,
 'services',coalesce((select json_agg(json_build_object('id',s.id::text,'name',s.name,'host',s.host) order by s.id)
 from "GatewayService" s where s.environment=e.id and s.namespace=p.namespace),'[]')) order by e.id)
 from "Environment" e left join "CredentialIssuer" i on i.id=e."credentialIssuer" where e.product=p.id),'[]')
 ) order by p.id),'[]')
FROM "Product" p LEFT JOIN "Dataset" d ON p.dataset=d.id
LEFT JOIN "Organization" o ON o.id=p.organization
LEFT JOIN "OrganizationUnit" u ON u.id=p."organizationUnit"
WHERE p.namespace=$1
