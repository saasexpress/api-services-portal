SELECT json_build_object('allAccessRequestsByNamespace',coalesce(json_agg(json_build_object(
 'id',r.id::text,'name',r.name,'additionalDetails',r."additionalDetails",'communication',r.communication,
 'createdAt',to_char(r."createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
 'requestor',json_build_object('name',u.name,'providerUsername',u."providerUsername",'provider',u.provider,'email',u.email),
 'application',json_build_object('name',a.name),
 'productEnvironment',json_build_object('id',e.id::text,'name',e.name,'additionalDetailsToRequest',e."additionalDetailsToRequest",
   'product',json_build_object('name',p.name)),
 'serviceAccess',json_build_object('consumer',json_build_object('id',sa.consumer::text))) ORDER BY r.id),'[]'))
FROM "AccessRequest" r JOIN "ServiceAccess" sa ON sa.id=r."serviceAccess"
JOIN "Environment" e ON e.id=r."productEnvironment" JOIN "Product" p ON p.id=e.product
JOIN "User" u ON u.id=r.requestor LEFT JOIN "Application" a ON a.id=r.application
WHERE p.namespace=$1 AND r."isComplete" IS NOT TRUE
