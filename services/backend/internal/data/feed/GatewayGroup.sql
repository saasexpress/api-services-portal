INSERT INTO "GatewayGroup"(name,namespace,"extSource","extForeignKey","extRecordHash","createdAt_utc","updatedAt_utc")
SELECT d->>'name',d->>'namespace','kong',d->>'id',coalesce(d->>'extRecordHash',''),now(),now()
FROM (SELECT $1::jsonb d) src
ON CONFLICT("extForeignKey") DO UPDATE SET name=excluded.name,namespace=excluded.namespace,"extRecordHash"=excluded."extRecordHash","updatedAt_utc"=now()
