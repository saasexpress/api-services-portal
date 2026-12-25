INSERT INTO "GatewayRoute"(name,namespace,methods,paths,hosts,tags,service,"extSource","extForeignKey","extRecordHash","createdAt_utc","updatedAt_utc")
SELECT coalesce(d->>'name',d->>'id'),d->>'namespace',d->>'methods',d->>'paths',coalesce(d->>'hosts','[]'),coalesce(d->>'tags','[]'),s.id,'kong',d->>'id',coalesce(d->>'extRecordHash',''),now(),now()
FROM (SELECT $1::jsonb d) src LEFT JOIN "GatewayService" s ON s."extForeignKey"=d#>>'{service,id}'
ON CONFLICT(name) DO UPDATE SET namespace=excluded.namespace,methods=excluded.methods,paths=excluded.paths,
 hosts=excluded.hosts,tags=excluded.tags,service=excluded.service,"extForeignKey"=excluded."extForeignKey",
 "extRecordHash"=excluded."extRecordHash","updatedAt_utc"=now()
RETURNING id
