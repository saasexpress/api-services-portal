package data

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed environment.sql
var ownedEnvironment string

type Ref struct {
	ID string `json:"id"`
}

type Relation struct {
	Connect       *Ref
	DisconnectAll bool
}

type Environment struct {
	Active, Approval                 bool
	Flow, AdditionalDetailsToRequest string
	Legal, CredentialIssuer          Relation
	Services                         struct{ Connect, Disconnect []Ref }
}

type Service struct {
	ID, Name, Host string
	Tags           []string
}

func (k Keycloak) Services(ctx context.Context, ns string) ([]Service, error) {
	var page struct {
		Data []Service
		Next *string
	}
	err := call(ctx, "GET", k.Kong+"/services?size=1000&tags="+url.QueryEscape("ns."+ns), "", nil, &page)
	if err != nil {
		return nil, err
	}
	if page.Next != nil {
		return nil, errors.New("service page exceeds limit")
	}
	for _, service := range page.Data {
		if !slices.Contains(service.Tags, "ns."+ns) {
			return nil, errors.New("unexpected service namespace")
		}
	}
	return page.Data, nil
}

func (k Keycloak) PluginNames(ctx context.Context, service string, issuer ...string) ([]string, error) {
	var page struct {
		Data []struct {
			Name    string
			Enabled bool
			Config  struct {
				Allowed  []string `json:"allowed_iss"`
				Template string   `json:"well_known_template"`
			}
			Consumer *Ref
			Route    *Ref
		}
	}
	if err := call(ctx, "GET", k.Kong+"/services/"+url.PathEscape(service)+"/plugins", "", nil, &page); err != nil {
		return nil, err
	}
	names := []string{}
	for _, p := range page.Data {
		if p.Enabled && p.Consumer == nil && p.Route == nil {
			if p.Name == "jwt-keycloak" && len(issuer) > 0 && !slices.Contains(p.Config.Allowed, issuer[0]) && !strings.HasPrefix(p.Config.Template, issuer[0]+"/") {
				continue
			}
			names = append(names, p.Name)
		}
	}
	return names, nil
}

func (s *Store) ServiceList(ctx context.Context, ns string, services []Service) (json.RawMessage, error) {
	var out json.RawMessage
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		ids := []string{}
		for _, service := range services {
			tags, _ := json.Marshal(service.Tags)
			ids = append(ids, service.ID)
			_, err := tx.Exec(ctx, `insert into "GatewayService"(name,host,namespace,tags,"extSource","extForeignKey","extRecordHash","createdAt_utc","updatedAt_utc")
 values($1,$2,$3,$4,'kong',$5,'',now() at time zone 'UTC',now() at time zone 'UTC')
 on conflict("extForeignKey") do update set name=excluded.name,host=excluded.host,tags=excluded.tags where "GatewayService".namespace=excluded.namespace`, service.Name, service.Host, ns, string(tags), service.ID)
			if err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `select coalesce(json_agg(json_build_object('id',id::text,'name',name,'environment',case when environment is not null then json_build_object('id',environment::text) end) order by id),'[]') from "GatewayService" where namespace=$1 and "extForeignKey"=any($2)`, ns, ids).Scan(&out)
	})
	return out, err
}

func (s *Store) Owned(ctx context.Context, ns, id string) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, ownedEnvironment, ns, id).Scan(&out)
	return out, err
}

func (s *Store) NewEnvironment(ctx context.Context, ns, product, name, appID string) (string, error) {
	var id string
	err := s.QueryRow(ctx, `insert into "Environment"(product,name,"appId",active,approval,flow)
 select id,$3,$4,false,false,'public' from "Product" p where namespace=$1 and id=$2::text::integer and not exists(select from "Environment" e where e.product=p.id and e.name=$3) returning id::text`, ns, product, name, appID).Scan(&id)
	return id, err
}

func (s *Store) ServiceKey(ctx context.Context, ns, id string) (string, error) {
	var key string
	err := s.QueryRow(ctx, `select "extForeignKey" from "GatewayService" where namespace=$1 and id=$2::text::int and "extSource"='kong'`, ns, id).Scan(&key)
	return key, err
}

func (s *Store) UpdateEnvironment(ctx context.Context, ns, id, org, unit string, e Environment) (string, error) {
	var name string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var legal, issuer *string
		if e.CredentialIssuer.Connect != nil {
			issuer = &e.CredentialIssuer.Connect.ID
		}
		if e.Legal.Connect != nil {
			legal = &e.Legal.Connect.ID
		}
		err := tx.QueryRow(ctx, `update "Environment" e set active=$3, approval=$4, flow=$5, legal=$6::text::int, "additionalDetailsToRequest"=$7,"credentialIssuer"=$10::text::int
 from "Product" p where e.product=p.id and p.namespace=$1 and e.id=$2::text::int and (($10::text is null and $5<>'client-credentials') or exists(select from "CredentialIssuer" i where i.id::text=$10 and i.namespace=$1 and i.flow=$5))
 and ((e."credentialIssuer" is not distinct from $10::text::int and e.flow=$5) or
 (not exists(select from "AccessRequest" r where r."productEnvironment"=e.id and not r."isComplete") and
 (not e.active or not exists(select from "GatewayService" gs where gs.environment=e.id) or not exists(select from "ServiceAccess" sa where sa."productEnvironment"=e.id))))
 and (not $3 or exists(select from "Dataset" d join "Organization" o on o.id=d.organization join "OrganizationUnit" u on u.id=d."organizationUnit" where p.dataset=d.id and o.name=$8 and u.name=$9))
 returning e.name`, ns, id, e.Active, e.Approval, e.Flow, legal, e.AdditionalDetailsToRequest, org, unit, issuer).Scan(&name)
		if err != nil {
			return err
		}
		for _, r := range e.Services.Disconnect {
			if _, err = tx.Exec(ctx, `update "GatewayService" set environment=null where namespace=$1 and id=$2::text::int and environment=$3::text::int`, ns, r.ID, id); err != nil {
				return err
			}
		}
		selected := []string{}
		for _, r := range e.Services.Connect {
			selected = append(selected, r.ID)
			tag, err := tx.Exec(ctx, `update "GatewayService" set environment=$3::text::int where namespace=$1 and id=$2::text::int and (environment is null or environment=$3::text::int)`, ns, r.ID, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
		}
		var extra bool
		if err = tx.QueryRow(ctx, `select exists(select from "GatewayService" where environment=$1::text::int and not(id::text=any($2)))`, id, selected).Scan(&extra); err != nil {
			return err
		}
		if extra {
			return errors.New("incomplete service selection")
		}
		return nil
	})
	return name, err
}

func (s *Store) EnvironmentIssuer(ctx context.Context, ns, env, id string) (string, error) {
	var issuer string
	err := s.QueryRow(ctx, `select d->>'issuerUrl' from "Environment" e join "Product" p on p.id=e.product join "CredentialIssuer" i on i.namespace=p.namespace cross join lateral jsonb_array_elements(i."environmentDetails"::jsonb) d where p.namespace=$1 and e.id::text=$2 and i.id::text=$3 and i.flow='client-credentials' and d->>'environment'=e.name`, ns, env, id).Scan(&issuer)
	return issuer, err
}
