package data

import (
	"context"
	"net/url"

	"github.com/jackc/pgx/v5"
)

type Target struct {
	Hosts    []string `json:"hosts,omitempty"`
	ID       string   `json:"id"`
	Name     string   `json:"name,omitempty"`
	External string   `json:"extForeignKey,omitempty"`
	Routes   []Target `json:"routes,omitempty"`
}
type Control struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Config   map[string]any `json:"config"`
	Service  *Target        `json:"service,omitempty"`
	Route    *Target        `json:"route,omitempty"`
	Consumer *Ref           `json:"consumer,omitempty"`
	Tags     []string       `json:"tags,omitempty"`
}

func (s *Store) Targets(ctx context.Context, ns, env string) ([]Target, error) {
	rows, err := s.Query(ctx, `select s.id::text,s.name,s."extForeignKey" from "GatewayService" s join "Environment" e on e.id=s.environment join "Product" p on p.id=e.product where s.namespace=$1 and p.namespace=$1 and e.id::text=$2 and s."extSource"='kong' order by s.id`, ns, env)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Target, error) {
		var t Target
		err := row.Scan(&t.ID, &t.Name, &t.External)
		return t, err
	})
}
func (k Keycloak) Routes(ctx context.Context, svc string) ([]Target, error) {
	var page struct {
		Data []Target
		Next *string
	}
	if err := call(ctx, "GET", k.Kong+"/services/"+url.PathEscape(svc)+"/routes?size=1000", "", nil, &page); err != nil {
		return nil, err
	}
	if page.Next != nil {
		return nil, ErrFlow
	}
	for j, r := range page.Data {
		page.Data[j].External = r.ID
	}
	return page.Data, nil
}
func (s *Store) ControlConsumer(ctx context.Context, ns, id, env string, byAccess bool) (string, string, error) {
	var consumer, flow string
	err := s.QueryRow(ctx, `select c."extForeignKey",e.flow from "GatewayConsumer" c join "ServiceAccess" sa on sa.consumer=c.id
 join "Environment" e on e.id=sa."productEnvironment" join "Product" p on p.id=e.product where p.namespace=$1 and (case when $4 then sa.id else c.id end)::text=$2 and e.id::text=$3 and sa.active and c."extSource"='kong' and not (coalesce(c.tags,'[]')::jsonb ? 'sdx')`, ns, id, env, byAccess).Scan(&consumer, &flow)
	return consumer, flow, err
}
func (k Keycloak) Controls(ctx context.Context, consumer string) ([]Control, error) {
	var page struct {
		Data []Control
		Next *string
	}
	if err := call(ctx, "GET", k.Kong+"/consumers/"+url.PathEscape(consumer)+"/plugins?size=1000", "", nil, &page); err != nil {
		return nil, err
	}
	if page.Next != nil {
		return nil, ErrFlow
	}
	return page.Data, nil
}
func (k Keycloak) WriteControl(ctx context.Context, c Control) (string, error) {
	method, path := "POST", k.Kong+"/plugins"
	if c.ID != "" {
		method = "PUT"
		path += "/" + url.PathEscape(c.ID)
	}
	var ref Ref
	err := call(ctx, method, path, "", c, &ref)
	return ref.ID, err
}
func (k Keycloak) DeleteControl(ctx context.Context, id string) error {
	return call(ctx, "DELETE", k.Kong+"/plugins/"+url.PathEscape(id), "", nil, nil)
}
