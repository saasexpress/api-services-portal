INSERT INTO "Metric"(name,query,day,metric,"values",namespace,service,"createdAt_utc","updatedAt_utc")
SELECT d->>'id',d->>'query',d->>'day',d->>'metric',d->>'values',coalesce(d#>>'{metric,namespace}',s.namespace),s.id,now(),now()
FROM (SELECT $1::jsonb d) src LEFT JOIN "GatewayService" s ON s.name=d#>>'{metric,service}'
ON CONFLICT(name) DO UPDATE SET "values"=excluded."values",namespace=excluded.namespace,service=excluded.service,"updatedAt_utc"=now()
