package data

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
)

//go:embed feed/*.sql
var feedSQL embed.FS
var ErrEntity = errors.New("unsupported entity")

func (s *Store) Feed(ctx context.Context, entity string, record json.RawMessage) error {
	if entity == "Task" {
		return s.SaveTask(ctx, record)
	}
	sql, err := feedSQL.ReadFile("feed/" + entity + ".sql")
	if err != nil {
		return ErrEntity
	}
	switch entity {
	case "GatewayService", "GatewayRoute", "GatewayConsumer":
		return s.feedGateway(ctx, entity, string(sql), record)
	}
	tag, err := s.Exec(ctx, string(sql), record)
	if err != nil {
		return fmt.Errorf("import %s: %w", entity, err)
	}
	if entity == "ServiceAccess" && tag.RowsAffected() == 0 {
		return ErrRequest
	}
	return nil
}

// The SDX control plane creates consumers asynchronously. Resolve the exact
// username on that control plane when the provisioner races a feeder update.
func (s *Store) FeedConsumer(ctx context.Context, name string) (json.RawMessage, error) {
	var out json.RawMessage
	query := `select coalesce(json_agg(json_build_object('username',username)),'[]') from "GatewayConsumer" where username=$1`
	if err := s.QueryRow(ctx, query, name).Scan(&out); err != nil {
		return nil, err
	}
	base := os.Getenv("SDX_KONG_ADMIN_URL")
	if len(out) > 2 || base == "" || name == "" || name == "." || name == ".." {
		return out, nil
	}
	var row struct {
		ID, Username string
		Tags         []string
	}
	err := call(ctx, "GET", strings.TrimRight(base, "/")+"/consumers/"+url.PathEscape(name), "", nil, &row)
	if err == Status(404) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if row.ID == "" || row.Username != name || !slices.ContainsFunc(row.Tags, func(tag string) bool { return strings.HasPrefix(tag, "ns.sdx-") }) {
		return out, nil
	}
	record, err := json.Marshal(map[string]any{"username": name, "extForeignKey": row.ID, "tags": row.Tags})
	if err != nil {
		return nil, err
	}
	if err = s.Feed(ctx, "GatewayConsumer", record); err != nil {
		return nil, err
	}
	err = s.QueryRow(ctx, query, name).Scan(&out)
	return out, err
}
