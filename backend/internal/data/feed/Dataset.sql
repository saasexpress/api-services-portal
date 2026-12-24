INSERT INTO "Dataset"(name,title,notes,tags,sector,license_title,view_audience,security_class,private,"isDraft","isInCatalog","extForeignKey","extSource",organization,"organizationUnit")
SELECT d->>'name',d->>'title',d->>'notes',d->>'tags',d->>'sector',d->>'license_title',d->>'view_audience',d->>'security_class',false,false,true,d->>'id',d->>'extSource',
 coalesce(o.id,j."Organization_left_id"),u.id
FROM (SELECT $1::jsonb d) src
LEFT JOIN "Organization" o ON o."extForeignKey"=d#>>'{organization,id}'
LEFT JOIN "OrganizationUnit" u ON u."extForeignKey"=d#>>'{organization,id}'
LEFT JOIN "Organization_orgUnits_many" j ON j."OrganizationUnit_right_id"=u.id
ON CONFLICT (name) DO UPDATE SET title=excluded.title,notes=excluded.notes,tags=excluded.tags,sector=excluded.sector,
 license_title=excluded.license_title,view_audience=excluded.view_audience,security_class=excluded.security_class,organization=excluded.organization,"organizationUnit"=excluded."organizationUnit"
