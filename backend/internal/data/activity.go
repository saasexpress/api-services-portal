package data

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type ActivityFilter struct {
	First, Skip                       int
	Users, ServiceAccounts, Consumers []string
	ActivityDate, TimeZone            string
}

func (s *Store) Activities(ctx context.Context, ns string, f ActivityFilter) ([]map[string]any, error) {
	return s.OrganizationActivities(ctx, []string{ns}, f)
}
func (s *Store) OrganizationActivities(ctx context.Context, names []string, f ActivityFilter) ([]map[string]any, error) {
	var keys []string
	for _, group := range []struct {
		prefix string
		items  []string
	}{{"actor:", f.Users}, {"actor:", f.ServiceAccounts}, {"consumer:", f.Consumers}} {
		if len(group.items) > 0 {
			keys = append(keys, group.prefix+group.items[0])
		}
	}
	if f.TimeZone == "" {
		f.TimeZone = "UTC"
	}
	rows, err := s.Query(ctx, `select a.id::text,coalesce(a.message,''),coalesce(a.result,''),coalesce(a.context,''),coalesce((select substr(key,7) from unnest(array[a."filterKey1",a."filterKey2",a."filterKey3",a."filterKey4"]) key where key like 'actor:%' limit 1),u.name,'Unknown Actor'),to_char(a."createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),a.blob::text,
 (select substr(key,10) from unnest(array[a."filterKey1",a."filterKey2",a."filterKey3",a."filterKey4"]) key where key like 'consumer:%' limit 1)
 from "Activity" a left join "User" u on u.id=a.actor where a.namespace=any($1::text[])
 and (coalesce(cardinality($2::text[]),0)=0 or array[a."filterKey1",a."filterKey2",a."filterKey3",a."filterKey4"] @> $2)
 and ($3::text='' or ((a."createdAt_utc" at time zone 'UTC') at time zone $4)::date=nullif($3,'')::date)
 order by a."createdAt_utc" desc,a.id desc limit $5 offset $6`, names, keys, f.ActivityDate, f.TimeZone, f.First, f.Skip)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, message, result, raw, actor, at string
		var blob, consumer *string
		if err := row.Scan(&id, &message, &result, &raw, &actor, &at, &blob, &consumer); err != nil {
			return nil, err
		}
		var structured struct {
			Message string
			Params  map[string]any
		}
		if json.Unmarshal([]byte(raw), &structured) == nil && structured.Message != "" {
			message = structured.Message
		}
		if structured.Params == nil {
			structured.Params = map[string]any{}
		}
		if _, ok := structured.Params["actor"]; !ok {
			structured.Params["actor"] = actor
		}
		if consumer != nil {
			structured.Params["consumer"] = *consumer
		}
		out := map[string]any{"id": id, "message": message, "result": result, "params": structured.Params, "activityAt": at, "blob": nil}
		if blob != nil {
			out["blob"] = map[string]string{"id": *blob}
		}
		return out, nil
	})
}

// Access events share the write transaction. The activity payload contains
// public names only, never the submitted controls, private keys or secrets.
func accessEvent(ctx context.Context, tx pgx.Tx, request, action, message string) error {
	_, err := tx.Exec(ctx, `insert into "Activity"(type,name,action,result,message,context,"refId",namespace,"filterKey1","filterKey2",actor,"createdAt_utc","updatedAt_utc")
 select 'AccessRequest',p.name,$2,'success',$3,
 json_build_object('message',$3::text,'params',json_build_object('actor',coalesce(u.name,u.username),'consumer',e."appId"||'-'||a."appId",'product',p.name,'environment',e.name))::text,
 r.id::text,p.namespace,'actor:'||coalesce(u.name,u.username),'consumer:'||e."appId"||'-'||a."appId",u.id,now(),now()
 from "AccessRequest" r join "User" u on u.id=r."updatedBy" join "Application" a on a.id=r.application
 join "Environment" e on e.id=r."productEnvironment" join "Product" p on p.id=e.product where r.id::text=$1`, request, action, message)
	return err
}

func (s *Store) GatewayEvent(ctx context.Context, ns, actor, action, kind, name string) error {
	_, err := s.Exec(ctx, `insert into "Activity"(type,name,action,result,message,context,"refId",namespace,"filterKey1","filterKey2","createdAt_utc","updatedAt_utc")
 values($4::text,$5::text,$3::text,'success',$2::text||' '||$3||' '||$4||' '||$5,
 json_build_object('message','{actor} {action} {entity} {name}','params',json_build_object('actor',$2::text,'action',$3::text,'entity',$4::text,'name',$5::text))::text,$1::text,$1,'actor:'||$2,$4||':'||$5,now(),now())`, ns, actor, action, kind, name)
	return err
}
