INSERT INTO "GatewayConsumer"(username,"customId","extSource","extForeignKey","extRecordHash",tags,"aclGroups","createdAt_utc","updatedAt_utc")
VALUES($1::jsonb->>'username',$1::jsonb->>'customId','kong',$1::jsonb->>'extForeignKey',coalesce($1::jsonb->>'extRecordHash',''),coalesce($1::jsonb->>'tags','[]'),coalesce($1::jsonb->>'aclGroups','[]'),now(),now())
ON CONFLICT(username) DO UPDATE SET tags=excluded.tags,"aclGroups"=excluded."aclGroups","updatedAt_utc"=now()
