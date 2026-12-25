INSERT INTO "GatewayService"(name,namespace,host,tags,"extSource","extForeignKey","extRecordHash","createdAt_utc","updatedAt_utc")
SELECT coalesce(d->>'name',d->>'id'),d->>'namespace',d->>'host',coalesce(d->>'tags','[]'),'kong',d->>'id',coalesce(d->>'extRecordHash',''),now(),now()
FROM (SELECT $1::jsonb d) src
ON CONFLICT(name) DO UPDATE SET namespace=excluded.namespace,host=excluded.host,tags=excluded.tags,
 "extForeignKey"=excluded."extForeignKey","extRecordHash"=excluded."extRecordHash","updatedAt_utc"=now()
RETURNING id
