INSERT INTO "Activity"("extRefId",type,name,action,result,message,context,"refId",namespace,"filterKey1","filterKey2","filterKey3","filterKey4","createdAt_utc","updatedAt_utc")
SELECT $1::jsonb->>'id',$1::jsonb->>'type',$1::jsonb->>'name',$1::jsonb->>'action',$1::jsonb->>'result',$1::jsonb->>'message',$1::jsonb->>'context',$1::jsonb->>'refId',$1::jsonb->>'gatewayId',$1::jsonb->>'filterKey1',$1::jsonb->>'filterKey2',$1::jsonb->>'filterKey3',$1::jsonb->>'filterKey4',now(),now()
WHERE coalesce($1::jsonb->>'filterKey1','') NOT LIKE 'sdx:%'
