-- A delayed callback must not overwrite a later operation.
UPDATE "ConnectionRequest" SET "provisionerStatus"=$1::jsonb->>'provisionerStatus',"updatedAt_utc"=now()
WHERE "clientId"=$1::jsonb->>'clientId' AND "serviceId"=$1::jsonb->>'serviceId'
AND "provisionerStatus"::jsonb->>'operationId'=$1::jsonb#>>'{provisionerStatus,operationId}'
AND "provisionerStatus"::jsonb->>'operation'=$1::jsonb#>>'{provisionerStatus,operation}'
AND "provisionerStatus"::jsonb->>'status' IN ('pending','deprovisioning')
AND $1::jsonb#>>'{provisionerStatus,status}' IN ('pending','deprovisioning','provisioned','deprovisioned','failed')
