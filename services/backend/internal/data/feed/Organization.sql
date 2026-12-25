WITH org AS (
 INSERT INTO "Organization"(name,title,description,sector,tags,"extSource","extForeignKey","extRecordHash")
 SELECT d->>'name',d->>'title',d->>'description',d->>'sector',coalesce(d->>'tags','[]'),d->>'extSource',d->>'id',coalesce(d->>'extRecordHash','') FROM (SELECT $1::jsonb d) src
 ON CONFLICT ("extForeignKey") DO UPDATE SET title=excluded.title,description=excluded.description,tags=excluded.tags,name=excluded.name,sector=excluded.sector
 RETURNING id
), units AS (
 INSERT INTO "OrganizationUnit"(name,title,description,sector,tags,"extSource","extForeignKey","extRecordHash")
 SELECT u->>'name',u->>'title',u->>'description',u->>'sector',coalesce(u->>'tags','[]'),u->>'extSource',u->>'id',coalesce(u->>'extRecordHash','')
 FROM jsonb_array_elements($1->'orgUnits') u
 ON CONFLICT ("extForeignKey") DO UPDATE SET title=excluded.title,description=excluded.description,tags=excluded.tags,name=excluded.name,sector=excluded.sector
 RETURNING id
)
INSERT INTO "Organization_orgUnits_many" SELECT org.id,units.id FROM org,units
WHERE NOT EXISTS(SELECT FROM "Organization_orgUnits_many" WHERE "Organization_left_id"=org.id AND "OrganizationUnit_right_id"=units.id)
