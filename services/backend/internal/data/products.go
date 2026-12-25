package data

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

//go:embed products.sql
var productList string

func (s *Store) ManagedProducts(ctx context.Context, namespace string) (json.RawMessage, error) {
	var rows json.RawMessage
	err := s.QueryRow(ctx, productList, namespace).Scan(&rows)
	return rows, err
}

func (s *Store) EditProduct(ctx context.Context, ns, id, name string, set bool, dataset *string) error {
	var found string
	return s.QueryRow(ctx, `update "Product" set name=coalesce(nullif($3,''),name),dataset=case when $4 then $5::text::integer else dataset end where namespace=$1 and id=$2::text::integer returning id::text`, ns, id, name, set, dataset).Scan(&found)
}

func (s *Store) WriteProduct(ctx context.Context, ns string, body json.RawMessage) (string, bool, error) {
	var id string
	var created bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `insert into "Product"(name,namespace,"appId",description) select d->>'name',$1,d->>'appId',d->>'description' from (select $2::jsonb d) src
 on conflict ("appId") do update set name=excluded.name,description=coalesce(excluded.description,"Product".description)
 where "Product".namespace=excluded.namespace returning id::text,(xmax=0)`, ns, body).Scan(&id, &created)
		if err != nil {
			return err
		}
		var children struct{ Environments []json.RawMessage }
		if err = json.Unmarshal(body, &children); err != nil {
			return err
		}
		for _, e := range children.Environments {
			var child string
			err = tx.QueryRow(ctx, `insert into "Environment"(product,"appId",name,active,approval,flow)
 select $1::text::int,d->>'appId',d->>'name',coalesce((d->>'active')::boolean,false),coalesce((d->>'approval')::boolean,false),coalesce(d->>'flow','public') from (select $2::jsonb d) src
 on conflict ("appId") do update set name=excluded.name,approval=excluded.approval,flow=excluded.flow
 where "Environment".product=excluded.product and "Environment".active=false returning id::text`, id, e).Scan(&child)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return id, created, err
}

func (s *Store) WriteDraft(ctx context.Context, ns string, body json.RawMessage) (string, bool, error) {
	var id string
	var created bool
	err := s.QueryRow(ctx, `insert into "Dataset"(name,title,notes,tags,license_title,security_class,view_audience,download_audience,record_publish_date,
 private,"isDraft","isInCatalog","extSource","extForeignKey",organization,"organizationUnit",contacts,resources)
 select d->>'name',d->>'title',d->>'notes',coalesce(d->>'tags','[]'),d->>'license_title',d->>'security_class',d->>'view_audience',d->>'download_audience',d->>'record_publish_date',
 false,true,false,'portal',$1,o.id,u.id,coalesce(d->>'contacts','[]'),coalesce(d->>'resources','[]')
 from (select $2::jsonb d) src
 left join "Organization" o on o.name=d->>'organization'
 left join "OrganizationUnit" u on u.name=d->>'organizationUnit'
 where (not(d?'organization') or o.id is not null) and (not(d?'organizationUnit') or exists(select from "Organization_orgUnits_many" where "Organization_left_id"=o.id and "OrganizationUnit_right_id"=u.id))
 on conflict(name) do update set title=excluded.title,notes=excluded.notes,tags=excluded.tags,license_title=excluded.license_title,
 security_class=excluded.security_class,view_audience=excluded.view_audience,download_audience=excluded.download_audience,record_publish_date=excluded.record_publish_date,
 organization=excluded.organization,"organizationUnit"=excluded."organizationUnit",contacts=excluded.contacts,resources=excluded.resources
 where "Dataset"."extSource"='portal' and "Dataset"."extForeignKey"=$1 and "Dataset"."isDraft"
 returning id::text,(xmax=0)`, ns, body).Scan(&id, &created)
	return id, created, err
}

func (s *Store) ExportProducts(ctx context.Context, ns string) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(jsonb_strip_nulls(jsonb_build_object('name',p.name,'appId',p."appId",'description',nullif(p.description,''),'dataset',d.name,
 'environments',coalesce((select jsonb_agg(jsonb_build_object('appId',e."appId",'name',e.name,'flow',e.flow,'approval',e.approval,'active',e.active,
 'additionalDetailsToRequest',nullif(e."additionalDetailsToRequest",''),'legal',l.reference,'credentialIssuer',i.name,
 'services',(select json_agg(s.name order by s.id) from "GatewayService" s where s.environment=e.id and s.namespace=p.namespace)) order by e.id)
 from "Environment" e left join "CredentialIssuer" i on i.id=e."credentialIssuer" left join "Legal" l on l.id=e.legal where e.product=p.id),'[]'::jsonb))) order by p.id),'[]')
 from "Product" p left join "Dataset" d on d.id=p.dataset where p.namespace=$1`, ns).Scan(&out)
	return out, err
}

func (s *Store) Draft(ctx context.Context, ns, name string) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `select jsonb_strip_nulls(jsonb_build_object('name',d.name,'title',d.title,'notes',d.notes,'license_title',d.license_title,
 'view_audience',d.view_audience,'download_audience',d.download_audience,'security_class',d.security_class,'record_publish_date',d.record_publish_date,
 'tags',d.tags::json,'contacts',d.contacts::json,'resources',d.resources::json,'organization',o.name,'organizationUnit',u.name,
 'isInDraft',d."isDraft",'isInCatalog',d."isInCatalog")) from "Dataset" d left join "Organization" o on o.id=d.organization
 left join "OrganizationUnit" u on u.id=d."organizationUnit" where d."extSource"='portal' and d."extForeignKey"=$1 and d."isDraft" and d.name=$2`, ns, name).Scan(&out)
	return out, err
}
func (s *Store) DeleteInactive(ctx context.Context, ns, appID string, product bool) (string, error) {
	query := `delete from "Environment" e using "Product" p where p.id=e.product and p.namespace=$1 and e."appId"=$2 and not e.active
 and not exists(select from "GatewayService" where environment=e.id) and not exists(select from "ServiceAccess" where "productEnvironment"=e.id)
 and not exists(select from "AccessRequest" where "productEnvironment"=e.id) returning e.id::text`
	if product {
		query = `delete from "Product" p where p.namespace=$1 and p."appId"=$2 and not exists(select from "Environment" where product=p.id) returning p.id::text`
	}
	var id string
	err := s.QueryRow(ctx, query, ns, appID).Scan(&id)
	return id, err
}

func (s *Store) RemoveCatalogItem(ctx context.Context, ns, id string, product bool) (string, error) {
	var name string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if product {
			if err := tx.QueryRow(ctx, `select name from "Product" where namespace=$1 and id::text=$2 for update`, ns, id).Scan(&name); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `select e.id,e.name from "Environment" e join "Product" p on p.id=e.product where p.namespace=$1 and (case when $3 then p.id else e.id end)::text=$2 for update of e`, ns, id, product)
		if err != nil {
			return err
		}
		ids := []int{}
		for rows.Next() {
			var eid int
			var env string
			if err = rows.Scan(&eid, &env); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, eid)
			if !product {
				name = env
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if !product && len(ids) == 0 {
			return pgx.ErrNoRows
		}
		var inUse bool
		if err = tx.QueryRow(ctx, `select exists(select from "AccessRequest" where "productEnvironment"=any($1)) or exists(select from "ServiceAccess" where "productEnvironment"=any($1))`, ids).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return ErrRequest
		}
		if _, err = tx.Exec(ctx, `update "GatewayService" set environment=null where namespace=$1 and environment=any($2)`, ns, ids); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from "Environment" where id=any($1)`, ids); err != nil {
			return err
		}
		if product {
			_, err = tx.Exec(ctx, `delete from "Product" where namespace=$1 and id::text=$2`, ns, id)
		}
		return err
	})
	return name, err
}

// Force permits removal of gateway configuration. It never permits deletion
// of pending access requests, consumer grants or active service accounts.
func (s *Store) RemoveGateway(ctx context.Context, ns string, decommission func() error) error {
	return s.RemoveGatewayWithAccounts(ctx, ns, "", nil, decommission)
}
func (s *Store) RemoveGatewayWithAccounts(ctx context.Context, ns, slug string, remove func(string, string) error, decommission func() error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select id from "Product" where namespace=$1 for update`, ns); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select e.id from "Environment" e join "Product" p on p.id=e.product where p.namespace=$1 for update of e`, ns); err != nil {
			return err
		}
		type ownedAccount struct {
			ID, Consumer   int
			Name, External string
		}
		var accounts []ownedAccount
		if remove != nil && slug != "" {
			rows, err := tx.Query(ctx, `select sa.id,c.id,sa.name,c."extForeignKey" from "ServiceAccess" sa join "GatewayConsumer" c on c.id=sa.consumer join "Environment" e on e.id=sa."productEnvironment"
 where sa.namespace=$1 and sa.application is null and sa."consumerType"='client' and e."appId"=$2 and starts_with(sa.name,'sa-'||$1||'-')
 and sa.name=c.username and c."customId"=c.username and c."extSource"='kong' and not exists(select from "ServiceAccess" other where other.consumer=c.id and other.id<>sa.id) for update of sa,c`, ns, slug)
			if err != nil {
				return err
			}
			accounts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ownedAccount])
			if err != nil {
				return err
			}
			for _, a := range accounts {
				if _, err = tx.Exec(ctx, `delete from "ServiceAccess" where id=$1`, a.ID); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `delete from "GatewayConsumer" where id=$1`, a.Consumer); err != nil {
					return err
				}
			}
		}
		var blocked bool
		err := tx.QueryRow(ctx, `with env as (select e.id from "Environment" e join "Product" p on e.product=p.id where p.namespace=$1)
 select exists(select from "AccessRequest" where "productEnvironment" in (select id from env))
 or exists(select from "ServiceAccess" where namespace=$1 or "productEnvironment" in (select id from env))
 or exists(select from "CredentialIssuer" i where i.namespace=$1 and (i."isShared" or exists(select from "CredentialIssuer" c where c."inheritFrom"=i.id)))`, ns).Scan(&blocked)
		if err != nil {
			return err
		}
		if blocked {
			return ErrRequest
		}
		for _, sql := range []string{
			`delete from "GatewayService" where namespace=$1 and "extSource"='kong'`,
			`delete from "Environment" where product in (select id from "Product" where namespace=$1)`,
			`delete from "Product" where namespace=$1`,
			`delete from "CredentialIssuer" where namespace=$1`,
		} {
			if _, err = tx.Exec(ctx, sql, ns); err != nil {
				return err
			}
		}
		for _, a := range accounts {
			if err := remove(a.Name, a.External); err != nil {
				return err
			}
		}
		return decommission()
	})
}

type PublicProduct struct {
	Name, AppID, Description, Dataset string
	Environments                      []struct {
		Name, AppID, Flow, CredentialIssuer string
		Active, Approval                    bool
		Services                            []string
	}
}

// Products without external IDs are keyed by gateway and product name. Never
// turn a protected environment into a public one through this import path.
func (s *Store) PublishPublic(ctx context.Context, ns, org, unit string, p PublicProduct) (string, bool, error) {
	var id string
	var created bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),hashtext($2))`, ns, p.Name); err != nil {
			return err
		}
		var dataset *int
		if p.Dataset != "" {
			if err := tx.QueryRow(ctx, `select d.id from "Dataset" d join "Organization" o on o.id=d.organization join "OrganizationUnit" u on u.id=d."organizationUnit"
   where d.name=$1 and o.name=$2 and u.name=$3 and (d."isInCatalog" or d."isDraft") for share of d`, p.Dataset, org, unit).Scan(&dataset); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `insert into "Product"(namespace,name,"appId",description,dataset)
  values($1,$2,coalesce((select "appId" from "Product" where namespace=$1 and name=$2),$3),nullif($4,''),$5)
  on conflict("appId") do update set description=coalesce(excluded.description,"Product".description),dataset=coalesce(excluded.dataset,"Product".dataset)
  where "Product".namespace=$1 and "Product".name=$2 returning id::text,xmax=0`, ns, p.Name, p.AppID, p.Description, dataset).Scan(&id, &created)
		if err != nil {
			return err
		}
		for _, e := range p.Environments {
			var eid int
			var issuer *int
			if e.CredentialIssuer != "" {
				if err = tx.QueryRow(ctx, `select id from "CredentialIssuer" where namespace=$1 and name=$2 and flow=$3 for share`, ns, e.CredentialIssuer, e.Flow).Scan(&issuer); err != nil {
					return err
				}
			}
			err = tx.QueryRow(ctx, `insert into "Environment"(product,name,"appId",active,approval,flow,"credentialIssuer")
   values($1::text::int,$2,coalesce((select "appId" from "Environment" where product::text=$1 and name=$2),$3),$4,$5,$6,$7)
   on conflict("appId") do update set active=excluded.active,approval=excluded.approval
   where "Environment".product::text=$1 and "Environment".name=$2 and "Environment".flow=excluded.flow and "Environment"."credentialIssuer" is not distinct from excluded."credentialIssuer" returning id`, id, e.Name, e.AppID, e.Active, e.Approval, e.Flow, issuer).Scan(&eid)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return id, created, err
}

// Publish bound services from a gateway-owned draft, with all child writes
// committed together. A stale sync must not rebind another product's service.
func (s *Store) PublishBound(ctx context.Context, ns string, p PublicProduct, keys map[string]string) (string, bool, error) {
	var id string
	var created bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `insert into "Product"(namespace,name,"appId",description,dataset)
   select $1,$2,coalesce((select "appId" from "Product" where namespace=$1 and name=$2),$3),nullif($4,''),d.id from "Dataset" d where d.name=$5 and d."isDraft" and d."extSource"='portal' and d."extForeignKey"=$1
   on conflict("appId") do update set name=excluded.name,description=coalesce(excluded.description,"Product".description),dataset=excluded.dataset
   where "Product".namespace=$1 and ("Product".dataset is null or "Product".dataset=excluded.dataset)
   returning id::text,xmax=0`, ns, p.Name, p.AppID, p.Description, p.Dataset).Scan(&id, &created)
		if err != nil {
			return err
		}
		for _, e := range p.Environments {
			var eid int
			var issuer *int
			if e.CredentialIssuer != "" {
				if err = tx.QueryRow(ctx, `select id from "CredentialIssuer" where namespace=$1 and name=$2 and flow=$3 for share`, ns, e.CredentialIssuer, e.Flow).Scan(&issuer); err != nil {
					return err
				}
			}
			err = tx.QueryRow(ctx, `insert into "Environment"(product,name,"appId",active,approval,flow,"credentialIssuer")
    values($1::text::int,$2,coalesce((select "appId" from "Environment" where product::text=$1 and name=$2),$3),$4,$5,$6,$7) on conflict("appId") do update set active=excluded.active,approval=excluded.approval
    where "Environment".product::text=$1 and "Environment".name=$2 and "Environment".flow=$6 and "Environment"."credentialIssuer" is not distinct from excluded."credentialIssuer" returning id`, id, e.Name, e.AppID, e.Active, e.Approval, e.Flow, issuer).Scan(&eid)
			if err != nil {
				return err
			}
			for _, name := range e.Services {
				tag, err := tx.Exec(ctx, `update "GatewayService" set environment=$1 where namespace=$2 and name=$3 and "extForeignKey"=$4 and "extSource"='kong' and (environment is null or environment=$1)`, eid, ns, name, keys[name])
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return ErrRequest
				}
			}
			if _, err = tx.Exec(ctx, `update "GatewayService" set environment=null where namespace=$1 and environment=$2 and not(name=any($3))`, ns, eid, e.Services); err != nil {
				return err
			}
		}
		return nil
	})
	return id, created, err
}
