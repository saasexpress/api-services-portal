INSERT INTO "Application"("appId",name,description,namespace,organization,"createdAt_utc","updatedAt_utc")
SELECT 'sdx:'||($1::jsonb->>'namespace')||':'||($1::jsonb->>'name'),$1::jsonb->>'name',coalesce($1::jsonb->>'description',''),$1::jsonb->>'namespace',
(SELECT id FROM "Organization" WHERE name=$1::jsonb->>'organization'),now(),now()
ON CONFLICT ("appId") DO UPDATE SET description=excluded.description,"updatedAt_utc"=now()
