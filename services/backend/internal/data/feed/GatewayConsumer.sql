INSERT INTO "GatewayConsumer"(username,"customId",namespace,"extSource","extForeignKey","extRecordHash",tags,"aclGroups","createdAt_utc","updatedAt_utc")
SELECT coalesce(d->>'username',d->>'custom_id',d->>'id'),coalesce(d->>'customId',d->>'custom_id'),d->>'namespace','kong',
 coalesce(d->>'extForeignKey',d->>'id'),coalesce(d->>'extRecordHash',''),coalesce(d->>'tags','[]'),coalesce(d->>'aclGroups','[]'),now(),now()
FROM (SELECT $1::jsonb d) src
ON CONFLICT(username) DO UPDATE SET tags=excluded.tags,"aclGroups"=excluded."aclGroups","updatedAt_utc"=now(),
 namespace=excluded.namespace,"customId"=coalesce(excluded."customId","GatewayConsumer"."customId"),
 "extForeignKey"=excluded."extForeignKey","extRecordHash"=excluded."extRecordHash"
RETURNING id
