package data

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
)

type ApplicationInput struct {
	Name        string
	Description *string
}

func (s *Store) CreateApplication(ctx context.Context, owner, appID string, a ApplicationInput) (json.RawMessage, error) {
	var out json.RawMessage
	// A browser retry after a lost response has a new generated app ID. Only
	// reuse a recent, unchanged, unused application belonging to this user.
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),hashtext($2))`, owner, a.Name); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `select json_build_object('id',id::text,'appId',"appId",'name',name) from "Application" a
 where owner::text=$1 and name=$2 and description=coalesce($3,'') and namespace is null
 and "createdAt_utc"="updatedAt_utc" and "createdAt_utc">now()-interval '1 minute'
 and not exists(select from "AccessRequest" where application=a.id) and not exists(select from "ServiceAccess" where application=a.id)
 order by id desc limit 1 for update`, owner, a.Name, a.Description).Scan(&out)
		if err != pgx.ErrNoRows {
			return err
		}
		return tx.QueryRow(ctx, `insert into "Application"(owner,"appId",name,description,"createdAt_utc","updatedAt_utc")
 values($1::text::integer,$2,$3,coalesce($4,''),now(),now()) returning json_build_object('id',id::text,'appId',"appId",'name',name)`, owner, appID, a.Name, a.Description).Scan(&out)
	})
	return out, err
}

func (s *Store) UpdateApplication(ctx context.Context, owner, id string, a ApplicationInput) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `update "Application" set name=$3,description=coalesce($4,''),"updatedAt_utc"=now()
 where owner=$1::text::integer and id::text=$2 returning json_build_object('id',id::text)`, owner, id, a.Name, a.Description).Scan(&out)
	return out, err
}

// DeleteApplication holds the application lock throughout revocation. A concurrent
// collection or a request belonging to a different owner cannot be swept up.
func (s *Store) DeleteApplication(ctx context.Context, owner, id string, remove func(string, *ManagedClient) error) (json.RawMessage, error) {
	var out json.RawMessage
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var pk int
		if err := tx.QueryRow(ctx, `select id from "Application" where owner::text=$1 and id::text=$2 for update`, owner, id).Scan(&pk); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select id::text from "ServiceAccess" where application=$1 order by id for update`, pk)
		if err != nil {
			return err
		}
		grants, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, grant := range grants {
			if err = revokeGrant(ctx, tx, "", grant, false, owner, remove); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `delete from "AccessRequest" where application=$1 and requestor::text=$2 and "serviceAccess" is null`, pk, owner); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `delete from "Application" where id=$1 and not exists(select from "AccessRequest" where application=$1) and not exists(select from "ServiceAccess" where application=$1) returning json_build_object('id',id::text,'name',name)`, pk).Scan(&out)
	})
	return out, err
}

func (s *Store) Form(ctx context.Context, owner, id, ns string) (map[string]any, error) {
	var public, managed, self json.RawMessage
	err := s.QueryRow(ctx, `with products as (
 select p.namespace,p.dataset,json_build_object('id',p.id::text,'name',p.name,'environments',
 json_agg(json_build_object('id',e.id::text,'name',e.name,'approval',e.approval,'active',e.active,
 'flow',e.flow,'additionalDetailsToRequest',e."additionalDetailsToRequest",
 'legal',case when l.id is not null then json_build_object('title',l.title,'description',l.description,'link',l.link,'reference',l.reference) end,
 'credentialIssuer',case when i.id is not null then json_build_object('clientAuthenticator',i."clientAuthenticator") end)
 order by e.id)) as product
 from "Product" p join "Environment" e on e.product=p.id and e.active
 left join "Legal" l on l.id=e.legal left join "CredentialIssuer" i on i.id=e."credentialIssuer"
 where p.id::text=$2 group by p.id)
 select coalesce(json_agg(product) filter(where dataset is not null),'[]'),
 coalesce(json_agg(product) filter(where $3::text<>'' and namespace=$3),'[]'),
 (select json_build_object('legalsAgreed',"legalsAgreed") from "User" where id=$1::text::int)
 from products`, owner, id, ns).Scan(&public, &managed, &self)
	if err != nil {
		return nil, err
	}
	apps, err := s.Applications(ctx, owner, false)
	return map[string]any{"mySelf": self, "myApplications": apps, "allDiscoverableProducts": public, "allProductsByNamespace": managed}, err
}
