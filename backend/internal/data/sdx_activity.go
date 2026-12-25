package data

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"net/url"
	"os"
	"strings"
)

type eventWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// Catalog events use an explicit set of public fields. Private runtime-group
// activity and credentials must not be exposed by the catalog endpoint.
func sdxEvent(ctx context.Context, db eventWriter, org, entity, action string, params map[string]any, blob any) error {
	scope := "catalog"
	if entity == "RuntimeGroup" {
		scope = "organization"
	}
	params["organization"], params["action"], params["entity"] = org, action, entity
	raw, err := json.Marshal(map[string]any{"params": params, "message": "{entity} {action} for {organization}", "blob": blob})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `insert into "Activity"(type,name,action,result,message,context,"refId",namespace,"filterKey1","createdAt_utc","updatedAt_utc") values($1,$2,$3,'success',$1::text||' '||$3::text,$4,$2,'sdx/'||$2::text,$5,now(),now())`, entity, org, action, string(raw), "sdx:"+scope)
	return err
}
func (s *Store) SDXEvent(ctx context.Context, org, entity, action string, params map[string]any, blob any) error {
	return sdxEvent(ctx, s.Pool, org, entity, action, params, blob)
}
func (s *Store) SDXActivity(ctx context.Context, org string, public bool, limit, skip int) ([]map[string]any, error) {
	rows, err := s.Query(ctx, `select context::jsonb||jsonb_build_object('result',result,'activityAt',to_char("createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')) from "Activity" where "filterKey1" in ('sdx:catalog','sdx:organization') and (not $2 or "filterKey1"='sdx:catalog') and ($1::text='' or namespace='sdx/'||$1) order by "createdAt_utc" desc,id desc limit $3 offset $4`, org, public, limit, skip)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}
func RequestCSR(ctx context.Context, org, name, env string, user Identity) (any, error) {
	var result any
	uri := strings.TrimRight(os.Getenv("PROVISIONER_URL"), "/") + "/organizations/" + url.PathEscape(org) + "/runtime-groups/" + url.PathEscape(name) + "/environments/" + url.PathEscape(env) + "/csr"
	err := call(ctx, "POST", uri, "", map[string]string{"requester_name": user.Name, "requester_email": user.Email}, &result)
	return result, err
}

func (s *Store) PersonalActivity(ctx context.Context, email string, first, skip int, asc bool) ([]map[string]any, error) {
	order := "desc"
	if asc {
		order = "asc"
	}
	rows, err := s.Query(ctx, `select json_strip_nulls(json_build_object('message',coalesce(nullif(context,'')::json->>'message',message),'params',nullif(context,'')::json->'params','result',result,'activityAt',to_char("createdAt_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),'blob',nullif(context,'')::json->'blob')) from "Activity" where "filterKey1"=$1 order by "createdAt_utc" `+order+`,id `+order+` limit $2 offset $3`, "personal:"+strings.ToLower(strings.TrimSpace(email)), first, skip)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}
