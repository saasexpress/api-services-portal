package data

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
)

type OrgRecord struct {
	Name, Title, Description, ExtSource, ExtForeignKey, ExtRecordHash string
	Tags                                                              []string
	OrgUnits                                                          []OrgRecord
}

// Organization names also identify Keycloak resources. Serialize name checks
// since the imported schema has a unique external key but no unique name.
func (s *Store) WriteOrganization(ctx context.Context, record OrgRecord) (string, bool, error) {
	var id string
	var created bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `lock table "Organization","OrganizationUnit" in share row exclusive mode`); err != nil {
			return err
		}
		save := func(table string, r OrgRecord) (string, bool, error) {
			if r.ExtForeignKey == "" {
				r.ExtForeignKey = r.Name
			}
			if r.ExtSource == "" {
				r.ExtSource = "custom"
			}
			if r.Tags == nil {
				r.Tags = []string{}
			}
			tags, _ := json.Marshal(r.Tags)
			var key string
			var fresh, unchanged bool
			if err := tx.QueryRow(ctx, `select exists(select from `+table+` where name=$1 and title=$2 and description=$3 and tags=$4)`, r.Name, r.Title, r.Description, string(tags)).Scan(&unchanged); err != nil {
				return "", false, err
			}
			query := `insert into ` + table + ` as owner(name,title,description,tags,"extSource","extForeignKey","extRecordHash")
   select $1,$2,$3,$4,$5,$6,$7 where not exists(select from ` + table + ` where name=$1 and "extForeignKey" is distinct from $6)
   on conflict("extForeignKey") do update set title=excluded.title,description=excluded.description,tags=excluded.tags,"extRecordHash"=excluded."extRecordHash"
   where owner.name=excluded.name and owner."extSource"=excluded."extSource" returning id::text,xmax=0`
			err := tx.QueryRow(ctx, query, r.Name, r.Title, r.Description, string(tags), r.ExtSource, r.ExtForeignKey, r.ExtRecordHash).Scan(&key, &fresh)
			if err == nil && !unchanged {
				entity, action := "Organization", "registered"
				params := map[string]any{}
				if table == `"OrganizationUnit"` {
					entity = "OrganizationUnit"
					params["orgUnit"] = r.Name
				}
				if !fresh {
					entity = "OrganizationProfile"
					action = "updated"
				}
				err = sdxEvent(ctx, tx, record.Name, entity, action, params, map[string]string{"title": r.Title, "description": r.Description})
			}
			return key, fresh, err
		}
		var err error
		id, created, err = save(`"Organization"`, record)
		if err != nil {
			return err
		}
		for _, unit := range record.OrgUnits {
			uid, _, err := save(`"OrganizationUnit"`, unit)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `insert into "Organization_orgUnits_many"("Organization_left_id","OrganizationUnit_right_id") select $1::text::int,$2::text::int where not exists(select from "Organization_orgUnits_many" where "Organization_left_id"::text=$1 and "OrganizationUnit_right_id"::text=$2)`, id, uid); err != nil {
				return err
			}
		}
		return nil
	})
	return id, created, err
}

func (s *Store) OrgDatasets(ctx context.Context, org, name string) ([]json.RawMessage, error) {
	rows, err := s.Query(ctx, `select json_strip_nulls(json_build_object(
 'name',d.name,'license_title',d.license_title,'security_class',d.security_class,'view_audience',d.view_audience,'download_audience',d.download_audience,
 'record_publish_date',d.record_publish_date,'notes',d.notes,'title',d.title,'isInCatalog',d."isInCatalog",'isDraft',d."isDraft",
 'contacts',coalesce((select json_agg(json_build_object('role',item->>'role','name',item->>'name','email',item->>'email')) from json_array_elements(d.contacts::json) item),'[]'),
 'resources',coalesce((select json_agg(json_build_object('name',item->>'name','url',item->>'url','format',item->>'format')) from json_array_elements(d.resources::json) item),'[]'),
 'tags',d.tags::json,
 'organization',case when $2<>'' then json_build_object('name',o.name,'title',o.title,'tags',o.tags::json,'description',o.description) else to_json(o.name) end,
 'organizationUnit',case when $2<>'' and u.id is not null then json_build_object('name',u.name,'title',u.title,'tags',u.tags::json,'description',u.description) else to_json(u.name) end))
 from "Dataset" d join "Organization" o on o.id=d.organization left join "OrganizationUnit" u on u.id=d."organizationUnit"
 where o.name=$1 and d."isDraft" and ($2='' or d.name=$2) order by d.id`, org, name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

func (s *Store) RemoveOrgDraft(ctx context.Context, org, name string) (string, error) {
	var id string
	err := s.QueryRow(ctx, `delete from "Dataset" d using "Organization" o where d.organization=o.id and o.name=$1 and d.name=$2 and d."isDraft" and not d."isInCatalog" and d."extSource"='portal' and not exists(select from "Product" p where p.dataset=d.id) returning d.id::text`, org, name).Scan(&id)
	return id, err
}
