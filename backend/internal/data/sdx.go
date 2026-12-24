package data

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
)

type Subsystem struct {
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	PrivacyZone  *string `json:"privacyZone"`
	Integrations []struct {
		Client string `json:"integrationClientId"`
	} `json:"integrations"`
}

const sdxMembers = `with members as (
 select o.*, (select split_part(tag,':',2) from jsonb_array_elements_text(nullif(o.tags,'')::jsonb) tag where split_part(tag,':',1)='member_class' limit 1) class,
 (select split_part(tag,':',2) from jsonb_array_elements_text(nullif(o.tags,'')::jsonb) tag where split_part(tag,':',1)='member_id' limit 1) member
 from "Organization" o where jsonb_typeof(nullif(o.tags,'')::jsonb)='array')
`

func (s *Store) SDXCatalog(ctx context.Context, org, name, client string, organizations bool) ([]map[string]any, error) {
	query := sdxMembers + `select json_strip_nulls(json_build_object('name',s.name,'description',nullif(s.description,''),'privacyZone',s."privacyZone",
 'clientId',m.class||'.'||m.member||'.'||s.name,
 'organization',json_build_object('name',m.name,'title',m.title,'description',m.description),
 'member',json_build_object('memberClass',m.class,'memberId',m.member),
 'gateway',case when $2::text<>'' or $1::text<>'' then json_build_object('id',s.namespace) end,
 'integrationClientIds',case when i.id is not null then json_build_array(i."integrationClientId") end))
 from members m join "Subsystem" s on s.organization=m.id left join "SubsystemIntegration" i on i.subsystem=s.id
 where m.class<>'' and m.member<>'' and ($1::text='' or m.name=$1) and ($2='' or m.class||'.'||m.member||'.'||s.name=$2)
 and ($3::text='' or i."integrationClientId"=$3) order by m.name,s.name`
	args := []any{org, name, client}
	if organizations {
		query = sdxMembers + `select json_strip_nulls(json_build_object('name',name,'title',title,'description',description,'publicBodyId',"publicBodyId",
'member',json_build_object('memberClass',class,'memberId',member))) from members where class<>'' and member<>'' and ($1::text='' or name=$1) order by name`
		args = []any{name}
	}
	rows, err := s.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}

func (s *Store) Subsystems(ctx context.Context, org string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_strip_nulls(json_build_object('name',s.name,'gatewayId',s.namespace,'organization',o.name,'description',s.description,'privacyZone',s."privacyZone",'integrations',case when i.id is not null then json_build_array(json_build_object('integrationClientId',i."integrationClientId")) end)) order by s.name),'[]') from "Subsystem" s join "Organization" o on s.organization=o.id left join "SubsystemIntegration" i on i.subsystem=s.id where o.name=$1`, org).Scan(&result)
	return result, err
}

var ErrDependencies = errors.New("Subsystem cannot be deleted because gateway configuration exists")

func (s *Store) ChangeSubsystem(ctx context.Context, org string, in Subsystem, remove bool, cleanup func(string) (bool, error)) (map[string]any, error) {
	out := map[string]any{"refKey": in.Name}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var oid, id int
		if err := tx.QueryRow(ctx, `select id from "Organization" where name=$1 for update`, org).Scan(&oid); err != nil {
			return err
		}
		if remove {
			var ns string
			if err := tx.QueryRow(ctx, `select id,namespace from "Subsystem" where organization=$1 and name=$2 for update`, oid, in.Name).Scan(&id, &ns); err != nil {
				return err
			}
			var client, provider, configured bool
			if err := tx.QueryRow(ctx, `select exists(select from "ConnectionRequest" where "clientOrganization"=$1 and split_part("clientId",'.',3)=$2 and "isActive"),exists(select from "ConnectionRequest" c join "OpenAPISpec" d on d.name=c."serviceId" where d.subsystem=$3 and c."isActive"),exists(select from "GatewayService" where namespace=$4)`, oid, in.Name, id, ns).Scan(&client, &provider, &configured); err != nil {
				return err
			}
			if client {
				return ErrActiveClient
			}
			if provider {
				return ErrActiveService
			}
			if configured {
				return ErrDependencies
			}
			rows, err := tx.Query(ctx, `delete from "OpenAPISpec" where subsystem=$1 returning name`, id)
			if err != nil {
				return err
			}
			names, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			children := []any{}
			for _, name := range names {
				if err = sdxEvent(ctx, tx, org, "Service", "removed", map[string]any{"serviceName": name, "subsystemName": in.Name}, nil); err != nil {
					return err
				}
				children = append(children, map[string]any{"result": "deleted", "id": name, "status": 200})
			}
			tag, err := tx.Exec(ctx, `delete from "SubsystemIntegration" where subsystem=$1`, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				children = append(children, map[string]string{"result": "deleted"})
			}
			if cleanup != nil {
				removed, err := cleanup(ns)
				if err != nil {
					return err
				}
				if removed {
					children = append(children, map[string]any{"id": ns, "status": 200, "result": "deleted"})
				}
			}
			out["childResults"] = children
			out["result"] = "deleted"
			_, err = tx.Exec(ctx, `delete from "Subsystem" where id=$1`, id)
			if err != nil {
				return err
			}
			return sdxEvent(ctx, tx, org, "Subsystem", "deleted", map[string]any{"subsystemName": in.Name}, nil)
		}
		var b [5]byte
		rand.Read(b[:])
		var fresh bool
		if err := tx.QueryRow(ctx, `insert into "Subsystem"(organization,name,slug,namespace,description,"privacyZone")
values($1,$2,$1::int::text||'.'||$2,$3,$4,$5)
on conflict(slug) do update set description=coalesce(excluded.description,"Subsystem".description),"privacyZone"=coalesce(excluded."privacyZone","Subsystem"."privacyZone")
where "Subsystem".organization=$1 and "Subsystem".name=$2 returning id,xmax=0`, oid, in.Name, "sdx-"+hex.EncodeToString(b[:]), in.Description, in.PrivacyZone).Scan(&id, &fresh); err != nil {
			return err
		}
		out["result"] = "updated"
		if fresh {
			out["result"] = "created"
		}
		if in.Integrations != nil {
			if _, err := tx.Exec(ctx, `delete from "SubsystemIntegration" where subsystem=$1`, id); err != nil {
				return err
			}
			for _, i := range in.Integrations {
				if _, err := tx.Exec(ctx, `insert into "SubsystemIntegration"(subsystem,"integrationClientId") values($1,$2)`, id, i.Client); err != nil {
					return err
				}
			}
		}
		return sdxEvent(ctx, tx, org, "Subsystem", out["result"].(string), map[string]any{"subsystemName": in.Name}, nil)
	})
	return out, err
}

var ErrActiveClient = errors.New("Subsystem cannot be deleted because it has active connection requests as a client")
var ErrActiveService = errors.New("Subsystem cannot be deleted because it has active connection requests as a service provider")
