SELECT json_build_object('myServiceAccesses',coalesce((
 SELECT json_agg(json_build_object('id',s.id::text,'name',s.name,'active',s.active,
 'credentialReference',s."credentialReference",'application',json_build_object('name',a.name),
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'flow',e.flow,
 'product',json_build_object('id',p.id::text,'name',p.name),
 'credentialIssuer',case when i.id is not null then json_build_object('clientAuthenticator',i."clientAuthenticator") end)) ORDER BY s.id)
 FROM "ServiceAccess" s JOIN "Application" a ON a.id=s.application
 JOIN "Environment" e ON e.id=s."productEnvironment" JOIN "Product" p ON p.id=e.product
 LEFT JOIN "CredentialIssuer" i ON i.id=e."credentialIssuer"
 WHERE a.owner::text=$1),'[]'),
 'myAccessRequests',coalesce((
 SELECT json_agg(json_build_object('id',r.id::text,'application',json_build_object('name',a.name),
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'product',json_build_object('id',p.id::text,'name',p.name)),
 'isComplete',r."isComplete",'isApproved',r."isApproved",'isIssued',r."isIssued") ORDER BY r.id)
 FROM "AccessRequest" r JOIN "Application" a ON a.id=r.application
 JOIN "Environment" e ON e.id=r."productEnvironment" JOIN "Product" p ON p.id=e.product
 WHERE r.requestor::text=$1 AND a.owner::text=$1 AND r."serviceAccess" IS NULL),'[]'))
