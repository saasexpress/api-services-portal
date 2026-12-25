package data

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
)

func (s *Store) Issuers(ctx context.Context, ns, id, flow string, shared bool) ([]map[string]any, error) {
	rows, err := s.Query(ctx, `select json_build_object('id',i.id::text,'name',i.name,'description',i.description,'isShared',i."isShared",'flow',i.flow,'mode',i.mode,'apiKeyName',i."apiKeyName",
 'clientAuthenticator',i."clientAuthenticator",'clientRoles',i."clientRoles",'clientMappers',i."clientMappers",'availableScopes',i."availableScopes",'resourceScopes',i."resourceScopes",'resourceType',i."resourceType",'resourceAccessScope',i."resourceAccessScope",'environmentDetails',i."environmentDetails",
 'owner',case when u.id is not null then json_build_object('name',u.name,'username',u.username,'id',u.id::text,'providerUsername',u."providerUsername",'email',u.email) end,
 'inheritFrom',case when parent.id is not null then json_build_object('name',parent.name) end,
 'environments',coalesce((select json_agg(json_build_object('name',e.name,'product',json_build_object('name',p.name))) from "Environment" e join "Product" p on p.id=e.product where e."credentialIssuer"=i.id and p.namespace=i.namespace),'[]'))
 from "CredentialIssuer" i left join "User" u on u.id=i.owner left join "CredentialIssuer" parent on parent.id=i."inheritFrom"
 where (case when $4 then i."isShared" else i.namespace=$1 end) and ($2='' or i.id::text=$2) and ($3='' or i.flow=$3) order by i.id`, ns, id, flow, shared)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[map[string]any])
}

func (s *Store) SaveIssuer(ctx context.Context, ns, uid, id string, d map[string]string) (string, error) {
	var out string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if id != "" {
			var previous string
			if err := tx.QueryRow(ctx, `select "environmentDetails" from "CredentialIssuer" where namespace=$1 and id::text=$2 and "isShared"=$3 and "inheritFrom" is null for update`, ns, id, d["isShared"] == "true").Scan(&previous); err != nil {
				return err
			}
			if _, ok := d["environmentDetails"]; !ok {
				d["environmentDetails"] = previous
			}
			var old, next []map[string]any
			if json.Unmarshal([]byte(previous), &old) != nil || json.Unmarshal([]byte(d["environmentDetails"]), &next) != nil {
				return errors.New("invalid profile")
			}
			for j, env := range next {
				if env["exists"] == true {
					found := false
					for _, existing := range old {
						if existing["environment"] == env["environment"] {
							next[j] = existing
							found = true
							break
						}
					}
					if !found {
						return errors.New("unknown environment")
					}
				}
			}
			merged, err := json.Marshal(next)
			if err != nil {
				return err
			}
			d["environmentDetails"] = string(merged)
			return tx.QueryRow(ctx, `update "CredentialIssuer" set description=coalesce(d->>'description',description),"updatedBy"=nullif($3::text,'')::int,"updatedAt_utc"=now(),"environmentDetails"=d->>'environmentDetails',"availableScopes"=coalesce(d->>'availableScopes',"availableScopes"),"clientRoles"=coalesce(d->>'clientRoles',"clientRoles"),"clientMappers"=coalesce(d->>'clientMappers',"clientMappers"),"resourceScopes"=coalesce(d->>'resourceScopes',"resourceScopes"),"resourceType"=coalesce(d->>'resourceType',"resourceType"),"resourceAccessScope"=coalesce(d->>'resourceAccessScope',"resourceAccessScope")
 from (select $4::jsonb d) src where namespace=$1 and id::text=$2 and name=d->>'name' and flow=d->>'flow' and "clientAuthenticator"=d->>'clientAuthenticator' returning id::text`, ns, id, uid, d).Scan(&out)
		}
		// Retry an identical creation from the same owner without duplicating or replacing credentials.
		if uid != "" && d["parentID"] == "" {
			err := tx.QueryRow(ctx, `select id::text from "CredentialIssuer" i,(select $2::jsonb d) src
 where namespace=$1 and owner::text=$3 and "isShared"=coalesce((d->>'isShared')::boolean,false) and "inheritFrom" is null
 and name=d->>'name' and flow=d->>'flow' and "clientAuthenticator"=d->>'clientAuthenticator'
 and mode=coalesce(d->>'mode','auto') and "apiKeyName"=coalesce(d->>'apiKeyName','X-API-KEY')
 and "environmentDetails"::jsonb=(d->>'environmentDetails')::jsonb
 and "availableScopes" is not distinct from d->>'availableScopes' and "clientRoles" is not distinct from d->>'clientRoles'
 and "clientMappers" is not distinct from d->>'clientMappers' and "resourceScopes" is not distinct from d->>'resourceScopes'
 and "resourceType" is not distinct from d->>'resourceType' and "resourceAccessScope" is not distinct from d->>'resourceAccessScope'`, ns, d, uid).Scan(&out)
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return tx.QueryRow(ctx, `insert into "CredentialIssuer"(namespace,name,description,"inheritFrom","clientId",flow,mode,"clientAuthenticator","environmentDetails","availableScopes","clientRoles","clientMappers","resourceScopes","resourceType","resourceAccessScope","apiKeyName","isShared",owner,"createdBy","updatedBy","createdAt_utc","updatedAt_utc")
 select $1,d->>'name',d->>'description',(d->>'parentID')::int,d->>'profileClient',d->>'flow',coalesce(d->>'mode','auto'),d->>'clientAuthenticator',d->>'environmentDetails',d->>'availableScopes',d->>'clientRoles',d->>'clientMappers',d->>'resourceScopes',d->>'resourceType',d->>'resourceAccessScope',coalesce(d->>'apiKeyName','X-API-KEY'),coalesce((d->>'isShared')::boolean,false),u,u,u,now(),now() from (select $2::jsonb d,nullif($3::text,'')::int u) src where not (d?'parentID') or exists(select from "CredentialIssuer" where id::text=d->>'parentID' and "isShared") returning id::text`, ns, d, uid).Scan(&out)
	})
	return out, err
}

func (s *Store) DeleteIssuer(ctx context.Context, ns, id string) (string, error) {
	var name string
	err := s.QueryRow(ctx, `delete from "CredentialIssuer" i where namespace=$1 and id::text=$2 and not "isShared" and "inheritFrom" is null and not exists(select from "Environment" where "credentialIssuer"=i.id) returning name`, ns, id).Scan(&name)
	return name, err
}

func (s *Store) IssuerOwner(ctx context.Context, username string) (string, error) {
	var id string
	err := s.QueryRow(ctx, `select id::text from "User" where username=$1`, username).Scan(&id)
	return id, err
}

// A repeat import of an existing shared issuer must never transfer its ownership.
func (s *Store) SameSharedIssuer(ctx context.Context, d map[string]string) (bool, error) {
	var found bool
	err := s.QueryRow(ctx, `select exists(select from "CredentialIssuer" i,(select $1::jsonb d) v where i."isShared" and name=d->>'name' and flow=d->>'flow' and "clientAuthenticator"=d->>'clientAuthenticator' and mode=d->>'mode' and description is not distinct from d->>'description' and "environmentDetails"::jsonb=(d->>'environmentDetails')::jsonb)`, d).Scan(&found)
	return found, err
}
