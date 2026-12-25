WITH product AS (
 INSERT INTO "Product"("appId",name,namespace,description) VALUES ($1::jsonb->>'appId',$1->>'name',$1->>'namespace',$1->>'description')
 ON CONFLICT ("appId") DO UPDATE SET name=excluded.name,description=excluded.description RETURNING id
)
INSERT INTO "Environment"("appId",name,active,approval,flow,product,legal,"credentialIssuer")
SELECT e->>'appId',e->>'name',(e->>'active')::boolean,(e->>'approval')::boolean,e->>'flow',product.id,
 (SELECT id FROM "Legal" WHERE reference=e->>'legal'),(SELECT id FROM "CredentialIssuer" WHERE name=e->>'credentialIssuer')
FROM product,jsonb_array_elements($1->'environments') e
ON CONFLICT ("appId") DO UPDATE SET active=excluded.active,approval=excluded.approval,flow=excluded.flow,legal=excluded.legal,"credentialIssuer"=excluded."credentialIssuer"
