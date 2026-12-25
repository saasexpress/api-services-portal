package data

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type RuntimeGroup struct {
	Name, Environment, Host, ConsumerEndpoint, SDXEndpoint string
	HostedOrganizations                                    []string
}

func (s *Store) RuntimeGroups(ctx context.Context, org string, hosted bool) (json.RawMessage, error) {
	var raw json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_build_object('name',r.name,'environment',r.environment,'gatewayId',r.namespace,'organization',o.name,'host',r.host,'consumerEndpoint',r."consumerEndpoint",'sdxEndpoint',r."sdxEndpoint",'hostedOrganizations',members.names) order by r.id),'[]')
from "RuntimeGroup" r join "Organization" o on r.organization=o.id
cross join lateral (select array(select b.name from "RuntimeGroup_hostedOrganizations_many" j join "Organization" b on b.id=j."Organization_right_id" where j."RuntimeGroup_left_id"=r.id order by b.name) names) members
where case when $2 then $1=any(members.names) else o.name=$1 end`, org, hosted).Scan(&raw)
	return raw, err
}
func (s *Store) SaveRuntimeGroup(ctx context.Context, org string, r RuntimeGroup) (string, bool, error) {
	var id string
	var fresh bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),hashtext($2))`, r.Name, r.Environment); err != nil {
			return err
		}
		var owner int
		if err := tx.QueryRow(ctx, `select id from "Organization" where name=$1`, org).Scan(&owner); err != nil {
			return err
		}
		var previous string
		err := tx.QueryRow(ctx, `select id::text,"consumerEndpoint" from "RuntimeGroup" where name=$1 and environment=$2 for update`, r.Name, r.Environment).Scan(&id, &previous)
		if err == pgx.ErrNoRows {
			var b [5]byte
			rand.Read(b[:])
			fresh = true
			err = tx.QueryRow(ctx, `insert into "RuntimeGroup"(name,organization,environment,host,namespace,"sdxEndpoint","consumerEndpoint","createdAt_utc","updatedAt_utc") values($1,$2,$3,$4,$5,$6,$7,now(),now()) returning id::text`, r.Name, owner, r.Environment, r.Host, "sdx-"+hex.EncodeToString(b[:]), r.SDXEndpoint, r.ConsumerEndpoint).Scan(&id)
		} else if err == nil {
			if previous != r.ConsumerEndpoint {
				return ErrDependencies
			}
			err = tx.QueryRow(ctx, `update "RuntimeGroup" r set "sdxEndpoint"=$3,"updatedAt_utc"=now() from "Organization" o where r.id::text=$1 and r.organization=o.id and o.name=$2 returning r.id::text`, id, org, r.SDXEndpoint).Scan(&id)
		}
		if err != nil {
			return err
		}
		if r.HostedOrganizations != nil {
			if _, err = tx.Exec(ctx, `delete from "RuntimeGroup_hostedOrganizations_many" where "RuntimeGroup_left_id"::text=$1`, id); err != nil {
				return err
			}
			for _, name := range r.HostedOrganizations {
				tag, err := tx.Exec(ctx, `insert into "RuntimeGroup_hostedOrganizations_many"("RuntimeGroup_left_id","Organization_right_id") select $1::text::int,id from "Organization" where name=$2`, id, name)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return ErrRequest
				}
			}
		}
		action := "updated"
		if fresh {
			action = "created"
		}
		slices.Sort(r.HostedOrganizations)
		return sdxEvent(ctx, tx, org, "RuntimeGroup", action, map[string]any{"runtimeGroupName": r.Name, "environment": r.Environment, "hostedOrganizations": strings.Join(r.HostedOrganizations, ", ")}, nil)
	})
	return id, fresh, err
}

func (s *Store) RuntimeEndpoint(ctx context.Context, org, name, env string, remove bool) (string, error) {
	var endpoint string
	query := `select r."sdxEndpoint" from "RuntimeGroup" r join "Organization" o on o.id=r.organization where o.name=$1 and r.name=$2 and r.environment=$3`
	if !remove {
		err := s.QueryRow(ctx, query, org, name, env).Scan(&endpoint)
		return endpoint, err
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int
		if err := tx.QueryRow(ctx, `select r.id,r."sdxEndpoint" from "RuntimeGroup" r join "Organization" o on o.id=r.organization where o.name=$1 and r.name=$2 and r.environment=$3 and not exists(select from "GatewayService" where namespace=r.namespace) for update of r`, org, name, env).Scan(&id, &endpoint); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from "RuntimeGroup_hostedOrganizations_many" where "RuntimeGroup_left_id"=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from "RuntimeGroup" where id=$1`, id); err != nil {
			return err
		}
		return sdxEvent(ctx, tx, org, "RuntimeGroup", "deleted", map[string]any{"runtimeGroupName": name, "environment": env}, nil)
	})
	return endpoint, err
}
func CertToken(ctx context.Context, org, name, env string) (string, error) {
	base := strings.TrimRight(os.Getenv("PROVISIONER_URL"), "/")
	uri := base + "/organizations/" + url.PathEscape(org) + "/runtime-groups/" + url.PathEscape(name) + "/environments/" + url.PathEscape(env) + "/cert-token"
	var res struct{ Token string }
	err := call(ctx, "POST", uri, "", struct{}{}, &res)
	if err == nil && res.Token == "" {
		err = ErrFlow
	}
	return res.Token, err
}
