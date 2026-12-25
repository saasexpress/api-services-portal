INSERT INTO "CredentialIssuer"(name,namespace,description,flow,mode,"clientAuthenticator","clientMappers","authPlugin","environmentDetails","availableScopes","clientRoles","resourceScopes","resourceType","resourceAccessScope","apiKeyName","isShared",owner)
SELECT d->>'id',d->>'namespace',d->>'description',d->>'flow',d->>'mode',d->>'clientAuthenticator',d->>'clientMappers',d->>'authPlugin',
 d->>'environmentDetails',coalesce(d->>'availableScopes','[]'),coalesce(d->>'clientRoles','[]'),coalesce(d->>'resourceScopes','[]'),d->>'resourceType',d->>'resourceAccessScope',
 coalesce(d->>'apiKeyName','X-API-KEY'),coalesce((d->>'isShared')::boolean,false),(SELECT id FROM "User" WHERE email=d->>'owner' ORDER BY id LIMIT 1)
FROM (SELECT $1::jsonb d) src
ON CONFLICT (name) DO UPDATE SET description=excluded.description,"environmentDetails"=excluded."environmentDetails","resourceScopes"=excluded."resourceScopes","isShared"=excluded."isShared"
