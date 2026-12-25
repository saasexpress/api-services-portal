WITH products AS (
 SELECT id,name FROM "Product" WHERE namespace=$1
), environments AS (
 SELECT e.id,e.product,e.name,i."availableScopes",i."clientRoles"
 FROM "Environment" e JOIN products p ON p.id=e.product
 LEFT JOIN "CredentialIssuer" i ON i.id=e."credentialIssuer"
)
SELECT json_build_object('allProductsByNamespace',coalesce((
 SELECT json_agg(json_build_object('id',p.id::text,'name',p.name,'environments',
 coalesce((SELECT json_agg(json_build_object('id',e.id::text,'name',e.name) ORDER BY e.id)
 FROM environments e WHERE e.product=p.id),'[]')) ORDER BY p.id) FROM products p),'[]'),
 'allConsumerScopesAndRoles',json_build_object(
 'scopes',array(SELECT DISTINCT jsonb_array_elements_text("availableScopes"::jsonb) FROM environments ORDER BY 1),
 'roles',array(SELECT DISTINCT jsonb_array_elements_text("clientRoles"::jsonb) FROM environments ORDER BY 1)))
