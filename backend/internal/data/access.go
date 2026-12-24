package data

import (
	"context"
	_ "embed"
	"encoding/json"
)

//go:embed filter-options.sql
var filterOptionsSQL string

//go:embed consumers.sql
var consumersSQL string

//go:embed pending.sql
var pendingSQL string

//go:embed my-access.sql
var myAccessSQL string

func (s *Store) AccessView(ctx context.Context, subject string, doc string) (json.RawMessage, error) {
	if doc == "0c6fa7" {
		return s.FilterConsumers(ctx, subject, nil, nil)
	}
	sql := map[string]string{"92a948": filterOptionsSQL, "02ce40": pendingSQL, "0c2f56": myAccessSQL}[doc]
	if sql == "" {
		return nil, ErrFlow
	}
	var out json.RawMessage
	err := s.QueryRow(ctx, sql, subject).Scan(&out)
	return out, err
}
