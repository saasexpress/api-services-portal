package data

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Spec struct {
	Title, Description, Version, Summary, Environment, SpecVersion, Raw, Upstream, Subsystem, Suffix string
	Operations                                                                                       json.RawMessage
}
type Validation struct {
	Valid            bool
	Version, Ruleset string
}

// The validation service owns supported versions. A retired configured
// version falls back to the latest. Explicit versions must be supported.
func ValidateSpec(ctx context.Context, raw []byte, requested string) (Validation, error) {
	var out Validation
	base := strings.TrimRight(os.Getenv("OAS_VALIDATION_API_URL"), "/")
	var versions struct{ Versions []string }
	if err := call(ctx, "GET", base+"/versions", "", nil, &versions); err != nil {
		return out, err
	}
	if len(versions.Versions) == 0 {
		return out, ErrFlow
	}
	version := os.Getenv("OAS_VALIDATION_RULESET_VERSION")
	if !slices.Contains(versions.Versions, version) {
		version = versions.Versions[0]
	}
	if requested != "" {
		if !slices.Contains(versions.Versions, requested) {
			return out, ErrRequest
		}
		version = requested
	}
	base += "/versions/" + url.PathEscape(version) + "/rulesets"
	var rules struct{ Rulesets []string }
	if err := call(ctx, "GET", base, "", nil, &rules); err != nil {
		return out, err
	}
	rule := os.Getenv("OAS_VALIDATION_RULESET")
	if rule == "" {
		rule = "basic-ruleset"
	}
	if !slices.Contains(rules.Rulesets, rule) {
		return out, ErrFlow
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/"+url.PathEscape(rule)+"/validations", bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/yaml")
	if json.Valid(raw) {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return out, Status(res.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
		return out, err
	}
	if !out.Valid {
		return out, ErrRequest
	}
	return out, nil
}
func (s *Store) SaveSpec(ctx context.Context, org string, d Spec) (map[string]any, error) {
	var name, id string
	var fresh bool
	err := s.QueryRow(ctx, sdxMembers+`insert into "OpenAPISpec"(organization,subsystem,namespace,"upstreamUrl",version,title,summary,description,environment,operations,spec,"specVersion",ref,name)
 select o.id,s.id,s.namespace,nullif($3,''),$4,$5,$6,$7,$8,$9,$10,$11,
 upper($8)||'.'||o.class||'.'||o.member||'.'||$12,upper($8)||'.'||o.class||'.'||o.member||'.'||$12
 from members o join "Subsystem" s on s.organization=o.id where o.name=$1 and s.name=$2 and o.class<>'' and o.member<>''
 on conflict(ref) do update set "upstreamUrl"=coalesce(excluded."upstreamUrl","OpenAPISpec"."upstreamUrl"),version=excluded.version,title=excluded.title,summary=excluded.summary,description=excluded.description,operations=excluded.operations,spec=excluded.spec,"specVersion"=excluded."specVersion"
 where "OpenAPISpec".organization=excluded.organization and "OpenAPISpec".subsystem=excluded.subsystem
 returning id::text,name,xmax=0`, org, d.Subsystem, d.Upstream, d.Version, d.Title, d.Summary, d.Description, d.Environment, string(d.Operations), d.Raw, d.SpecVersion, d.Suffix).Scan(&id, &name, &fresh)
	result := "updated"
	if fresh {
		result = "created"
	}
	if err == nil {
		err = s.SDXEvent(ctx, org, "Service", "published", map[string]any{"subsystemName": d.Subsystem, "serviceName": name}, nil)
	}
	return map[string]any{"id": id, "refKey": name, "result": result, "status": 200}, err
}
func (s *Store) Specs(ctx context.Context, org, name string) ([]map[string]any, error) {
	rows, err := s.Query(ctx, sdxMembers+`select json_strip_nulls(json_build_object('name',d.name,'title',d.title,'description',d.description,'environment',d.environment,'specVersion',d."specVersion",'summary',d.summary,'version',d.version,'upstreamUrl',d."upstreamUrl",'operations',d.operations::json,'spec',case when $2::text<>'' then d.spec end,
'subsystem',json_build_object('name',s.name,'description',s.description,'privacyZone',s."privacyZone",'clientId',m.class||'.'||m.member||'.'||s.name,'organization',json_build_object('name',m.name),'member',json_build_object('memberClass',m.class,'memberId',m.member),'gateway',json_build_object('id',s.namespace),'integrationClientIds',case when i.id is null then '[]'::json else json_build_array(i."integrationClientId") end)))
from "OpenAPISpec" d join members m on m.id=d.organization join "Subsystem" s on s.id=d.subsystem and s.organization=m.id left join "SubsystemIntegration" i on i.subsystem=s.id
where ($1::text='' or m.name=$1) and ($2='' or d.name=$2) order by d.id`, org, name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}
func (s *Store) DeleteSpec(ctx context.Context, org, name string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int
		var sub string
		if err := tx.QueryRow(ctx, `select d.id,s.name from "OpenAPISpec" d join "Subsystem" s on s.id=d.subsystem join "Organization" o on o.id=d.organization where o.name=$1 and d.name=$2 for update of d`, org, name).Scan(&id, &sub); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `delete from "OpenAPISpec" where id=$1 and not exists(select from "ConnectionRequest" where "serviceId"=$2 and "isActive")`, id, name)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrDependencies
		}
		if err != nil {
			return err
		}
		return sdxEvent(ctx, tx, org, "Service", "removed", map[string]any{"subsystemName": sub, "serviceName": name}, nil)
	})
}
