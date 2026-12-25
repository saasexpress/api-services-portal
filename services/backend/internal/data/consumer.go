package data

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"slices"

	"github.com/jackc/pgx/v5"
)

//go:embed consumer.sql
var consumerSQL string

func (s *Store) Consumer(ctx context.Context, ns, id string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, consumerSQL, ns, id).Scan(&result)
	return result, err
}

func (s *Store) GrantOptions(ctx context.Context, ns string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.QueryRow(ctx, `select json_build_object('allProductsByNamespace',coalesce(json_agg(json_build_object('id',p.id::text,'name',p.name,'environments',
 coalesce((select json_agg(json_build_object('id',e.id::text,'name',e.name,'active',e.active,'flow',e.flow,
 'credentialIssuer',case when i.id is not null then json_build_object('name',i.name,'availableScopes',i."availableScopes",'clientRoles',i."clientRoles") end) order by e.id)
 from "Environment" e left join "CredentialIssuer" i on i.id=e."credentialIssuer" where e.product=p.id),'[]')) order by p.id),'[]')) from "Product" p where p.namespace=$1`, ns).Scan(&result)
	return result, err
}

func (s *Store) ChangeGrant(ctx context.Context, ns, consumer, env string, grant bool, apply func(string, string) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var external, group string
		var groups []string
		err := tx.QueryRow(ctx, `select c."extForeignKey",e."appId",coalesce(c."aclGroups",'[]')::json
 from "GatewayConsumer" c join "Environment" e on e.id::text=$3 join "Product" p on p.id=e.product
 where c.id::text=$2 and c."extSource"='kong' and p.namespace=$1 and (e.active or not $4)
 and e.flow in ('kong-api-key-acl','kong-acl-only')
 and exists(select from "ServiceAccess" s join "Environment" se on se.id=s."productEnvironment" join "Product" sp on sp.id=se.product
 where s.consumer=c.id and sp.namespace=$1 and s.active)
 and not exists(select from "ServiceAccess" s where s.consumer=c.id and s."productEnvironment"=e.id)
 and not exists(select from "AccessRequest" r join "ServiceAccess" s on s.id=r."serviceAccess" where s.consumer=c.id and not r."isComplete")
 for update of c,e,p`, ns, consumer, env, grant).Scan(&external, &group, &groups)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		if external == "" || group == "" || slices.Contains(groups, group) == grant {
			return ErrRequest
		}
		if grant {
			groups = append(groups, group)
		} else {
			groups = slices.DeleteFunc(groups, func(g string) bool { return g == group })
		}
		raw, _ := json.Marshal(groups)
		if _, err = tx.Exec(ctx, `update "GatewayConsumer" set "aclGroups"=$2,"updatedAt_utc"=now() where id::text=$1`, consumer, string(raw)); err != nil {
			return err
		}
		return apply(external, group)
	})
}

func (k Keycloak) RevokeACL(ctx context.Context, ns, consumer, group string) error {
	path := k.Kong + "/consumers/" + url.PathEscape(consumer) + "/acls"
	var page struct {
		Data []struct {
			ID, Group string
			Tags      []string
		}
	}
	if err := call(ctx, "GET", path+"?size=1000", "", nil, &page); err != nil {
		return err
	}
	for _, acl := range page.Data {
		if acl.ID != "" && acl.Group == group && slices.Contains(acl.Tags, "ns."+ns) {
			return k.RemoveACL(ctx, path+"/"+url.PathEscape(acl.ID))
		}
	}
	return ErrRequest
}

func (s *Store) FilterConsumers(ctx context.Context, ns string, products, envs []string, labels ...LabelFilter) (json.RawMessage, error) {
	var out json.RawMessage
	var label LabelFilter
	if len(labels) > 0 {
		label = labels[0]
	}
	err := s.QueryRow(ctx, consumersSQL, ns, products, envs, label.LabelGroup, label.Value).Scan(&out)
	return out, err
}

type LabelFilter struct{ LabelGroup, Value string }

func (s *Store) LabelGroups(ctx context.Context, ns string) ([]string, error) {
	var groups []string
	err := s.QueryRow(ctx, `select array(select distinct name from "Label" where namespace=$1 order by name)`, ns).Scan(&groups)
	return groups, err
}

func (s *Store) SaveLabels(ctx context.Context, ns, id string, labels []Label) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var consumer int
		err := tx.QueryRow(ctx, `select c.id from "GatewayConsumer" c join "ServiceAccess" sa on sa.consumer=c.id join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product where p.namespace=$1 and c.id::text=$2 and sa.active for update of c,sa`, ns, id).Scan(&consumer)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from "Label" where namespace=$1 and consumer=$2`, ns, consumer); err != nil {
			return err
		}
		for _, label := range labels {
			// The Portal submits an empty value list when deleting a group.
			if len(label.Values) == 0 {
				continue
			}
			values, _ := json.Marshal(label.Values)
			if _, err = tx.Exec(ctx, `insert into "Label"(namespace,consumer,name,value) values($1,$2,$3,$4)`, ns, consumer, label.Group, string(values)); err != nil {
				return err
			}
		}
		return nil
	})
}
