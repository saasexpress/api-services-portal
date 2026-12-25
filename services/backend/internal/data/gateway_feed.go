package data

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Update a Kong entity and replace its plugin associations atomically. Only
// the three literal entity names dispatched by Feed can reach this function.
func (s *Store) feedGateway(ctx context.Context, entity, query string, raw json.RawMessage) error {
	var row map[string]any
	if err := json.Unmarshal(raw, &row); err != nil {
		return err
	}
	if row == nil {
		return ErrRequest
	}
	namespace := "unknown"
	tags, _ := row["tags"].([]any)
	for _, item := range tags {
		if tag, ok := item.(string); ok && strings.HasPrefix(tag, "ns.") && strings.Count(tag, ".") == 1 {
			namespace = tag[3:]
			break
		}
	}
	row["namespace"] = namespace
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int
		if err := tx.QueryRow(ctx, query, row).Scan(&id); err != nil {
			return err
		}
		plugins, ok := row["plugins"].([]any)
		if !ok {
			return nil
		}
		join := pgx.Identifier{entity + "_plugins_many"}.Sanitize()
		left := pgx.Identifier{entity + "_left_id"}.Sanitize()
		if _, err := tx.Exec(ctx, "DELETE FROM "+join+" WHERE "+left+"=$1", id); err != nil {
			return err
		}
		for _, p := range plugins {
			var plugin int
			err := tx.QueryRow(ctx, `INSERT INTO "GatewayPlugin"(name,namespace,tags,config,"extSource","extForeignKey","extRecordHash","createdAt_utc","updatedAt_utc")
 SELECT d->>'name',$2,coalesce(d->>'tags','[]'),coalesce(d->>'config','{}'),'kong',d->>'id',coalesce(d->>'extRecordHash',''),now(),now()
 FROM (SELECT $1::jsonb d) src ON CONFLICT("extForeignKey") DO UPDATE SET name=excluded.name,namespace=excluded.namespace,tags=excluded.tags,
 config=excluded.config,"extRecordHash"=excluded."extRecordHash","updatedAt_utc"=now() RETURNING id`, p, namespace).
				Scan(&plugin)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO "+join+" ("+left+`,"GatewayPlugin_right_id") VALUES ($1,$2)`, id, plugin); err != nil {
				return err
			}
		}
		return nil
	})
}

func gatewayTable(entity string) (string, error) {
	switch entity {
	case "GatewayRoute", "GatewayService":
		return pgx.Identifier{entity}.Sanitize(), nil
	}
	return "", ErrEntity
}

func (s *Store) GatewayRecords(ctx context.Context, entity, namespace string) (json.RawMessage, error) {
	table, err := gatewayTable(entity)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = s.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('extForeignKey',"extForeignKey")),'[]') FROM `+table+` WHERE namespace=$1 AND "extSource"='kong'`, namespace).
		Scan(&result)
	return result, err
}

func (s *Store) DeleteGatewayRecord(ctx context.Context, entity, key string) error {
	table, err := gatewayTable(entity)
	if err != nil {
		return err
	}
	_, err = s.Exec(ctx, `DELETE FROM `+table+` WHERE "extForeignKey"=$1 AND "extSource"='kong'`, key)
	return err
}
