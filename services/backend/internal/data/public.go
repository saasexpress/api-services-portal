package data

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

//go:embed directory.sql
var directorySQL string

type Entry struct{ Dataset, Product map[string]any }

func (s *Store) Products(ctx context.Context, id string, v1 bool) ([]Entry, error) {
	return s.Preview(ctx, id, v1, "")
}

func (s *Store) Preview(ctx context.Context, id string, v1 bool, ns string) ([]Entry, error) {
	rows, err := s.Query(ctx, directorySQL, id, v1, ns)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
}

func (s *Store) Docs(ctx context.Context, slug string) (json.RawMessage, error) {
	var out json.RawMessage
	if slug == "" {
		err := s.QueryRow(ctx, `select coalesce(json_agg(json_build_object('slug',slug,'title',title,'description',description,'tags',tags::json) order by id),'[]') from "Content" where "isComplete"`).Scan(&out)
		return out, err
	}
	err := s.QueryRow(ctx, `select json_build_object('slug',slug,'title',title,'tags',tags::json,'content',content,'readme',readme,'githubRepository',"githubRepository",'publishDate',to_char("publishDate_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')) from "Content" where "isComplete" and "isPublic" and slug=$1`, slug).Scan(&out)
	return out, err
}

func (s *Store) RouteNames(ctx context.Context) (map[string]bool, error) {
	rows, err := s.Query(ctx, `select r.name,s.name,r.hosts::json from "GatewayRoute" r left join "GatewayService" s on s.id=r.service`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	taken := map[string]bool{}
	for rows.Next() {
		var route string
		var service *string
		var hosts []string
		if err = rows.Scan(&route, &service, &hosts); err != nil {
			return nil, err
		}
		taken[route] = true
		if service != nil {
			taken[*service] = true
		}
		for _, h := range hosts {
			taken[h] = true
		}
	}
	return taken, rows.Err()
}
