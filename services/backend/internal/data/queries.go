package data

import (
	"context"
	"encoding/json"
	"fmt"
)

// Static projections match the checked-in GraphQL documents. Variables are always bound.
func (s *Store) Lookup(ctx context.Context, id, value string, limit *int32) (json.RawMessage, error) {
	var sql string
	var args []any
	switch id {
	case "1e1ba6":
		sql = `SELECT name,title FROM "Organization" WHERE "extSource"='ckan' ORDER BY title`
	case "eb765e":
		sql = `SELECT id::text,name,title FROM "Organization" ORDER BY name DESC`
	case "baaf73":
		sql = `SELECT coalesce((SELECT json_agg(json_build_object('name',u.name,'title',u.title) ORDER BY u.id) FROM "Organization_orgUnits_many" j JOIN "OrganizationUnit" u ON u.id=j."OrganizationUnit_right_id" WHERE j."Organization_left_id"=o.id),'[]') AS "orgUnits" FROM "Organization" o WHERE name=$1 AND "extSource"='ckan'`
		args = []any{value}
	case "1af923":
		sql = `SELECT id::text,title,reference FROM "Legal" ORDER BY id`
	case "45c0fc", "fbb712":
		sql = `SELECT id::text,name,title FROM "Dataset" WHERE strpos(lower(name),lower($1))>0 ORDER BY id LIMIT $2`
		args = []any{value, limit}
	case "a7ee78":
		sql = `SELECT id::text,name,title FROM "Dataset" WHERE strpos(title,$1)>0 ORDER BY id LIMIT $2`
		args = []any{value, limit}
	default:
		return nil, fmt.Errorf("unsupported document")
	}
	var result json.RawMessage
	err := s.QueryRow(ctx, `SELECT coalesce(json_agg(item),'[]') FROM (`+sql+`) item`, args...).Scan(&result)
	return result, err
}
