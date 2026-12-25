WITH consumers AS (
 SELECT DISTINCT ON(c.id) c.id,c.username,a."consumerType",a."updatedAt_utc"
 FROM "ServiceAccess" a JOIN "GatewayConsumer" c ON c.id=a.consumer
 LEFT JOIN "Environment" e ON e.id=a."productEnvironment"
 LEFT JOIN "Product" p ON p.id=e.product
 WHERE ((a.namespace=$1 AND a."productEnvironment" IS NULL) OR p.namespace=$1)
 AND (($4::text<>'' AND EXISTS (SELECT FROM "Label" l WHERE l.consumer=c.id AND l.namespace=$1 AND l.name=$4 AND strpos(l.value,$5)>0))
 OR ($4='' AND coalesce(cardinality($2::text[]),0)=0 AND coalesce(cardinality($3::text[]),0)=0)
 OR ((coalesce(cardinality($2),0)>0 OR coalesce(cardinality($3),0)>0) AND EXISTS (
 SELECT FROM "Environment" target JOIN "Product" product ON product.id=target.product
 WHERE product.namespace=$1 AND (target.id=e.id OR c."aclGroups"::jsonb ? target."appId")
 AND (coalesce(cardinality($2),0)=0 OR product.id::text=any($2))
 AND (coalesce(cardinality($3),0)=0 OR target.name=any($3)))))
 ORDER BY c.id,a."updatedAt_utc" DESC,a.id DESC
), labels AS (
 SELECT l.consumer,l.name,l.value FROM "Label" l JOIN consumers c ON c.id=l.consumer WHERE l.namespace=$1
)
SELECT json_build_object(
 'allConsumerGroupLabels',array(SELECT DISTINCT name FROM "Label" WHERE namespace=$1 ORDER BY name),
 'getFilteredNamespaceConsumers',coalesce(json_agg(json_build_object(
  'id',c.id::text,'username',c.username,'consumerType',c."consumerType",
  'lastUpdated',to_char(c."updatedAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
  'labels',coalesce((SELECT json_agg(json_build_object('labelGroup',l.name,'values',l.value::json) ORDER BY l.name)
    FROM labels l WHERE l.consumer=c.id),'[]')) ORDER BY c.username),'[]'))
FROM consumers c
