INSERT INTO "ServiceAccess"(name,namespace,active,"aclEnabled","consumerType",consumer,application,"productEnvironment","createdAt_utc","updatedAt_utc")
SELECT $1::jsonb->>'name',p.namespace,($1::jsonb->>'active')::boolean,($1::jsonb->>'aclEnabled')::boolean,$1::jsonb->>'consumerType',c.id,a.id,e.id,now(),now()
FROM "Environment" e JOIN "Product" p ON p.id=e.product CROSS JOIN "GatewayConsumer" c CROSS JOIN "Application" a
WHERE e."appId"=$1::jsonb->>'productEnvironment' AND c.username=$1::jsonb->>'consumer'
AND a.name=$1::jsonb#>>'{application,name}' AND a.namespace=$1::jsonb#>>'{application,namespace}'
ON CONFLICT(name) DO UPDATE SET active=excluded.active,"aclEnabled"=excluded."aclEnabled","updatedAt_utc"=now()
WHERE "ServiceAccess".consumer=excluded.consumer AND "ServiceAccess".application=excluded.application AND "ServiceAccess"."productEnvironment"=excluded."productEnvironment"
