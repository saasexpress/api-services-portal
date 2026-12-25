package data

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresReads(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a seeded Portal test database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := Store{pool}
	for _, id := range []string{"1e1ba6", "eb765e", "baaf73", "1af923", "45c0fc", "fbb712", "a7ee78"} {
		if _, err := s.Lookup(ctx, id, "%", nil); err != nil {
			t.Error(id, err)
		}
	}
	for _, v := range []bool{false, true} {
		if _, err = s.Products(ctx, "", v); err != nil {
			t.Error(err)
		}
		if _, err = s.Products(ctx, "1", v); err != nil {
			t.Error(err)
		}
		if _, err = s.Accounts(ctx, "test", v); err != nil {
			t.Error(err)
		}
	}
	if _, err = s.ExportProducts(ctx, "platform"); err != nil {
		t.Error(err)
	}
	if _, err = s.Preview(ctx, "", false, "platform"); err != nil {
		t.Error(err)
	}
	if _, err = s.ManagedProducts(ctx, "platform"); err != nil {
		t.Error(err)
	}
	if _, err = s.Docs(ctx, ""); err != nil {
		t.Error(err)
	}
	if _, err = s.Form(ctx, "1", "1", "platform"); err != nil {
		t.Error(err)
	}
	if _, err = s.Applications(ctx, "1", true); err != nil {
		t.Error(err)
	}
	if _, err = s.RouteNames(ctx); err != nil {
		t.Error(err)
	}
	if _, err = s.EnvironmentID(ctx, "E0000000"); err != nil {
		t.Error(err)
	}
	units, err := s.Units(ctx, "ministry-of-health")
	if err != nil || len(units) == 0 {
		t.Fatal("seeded units", err)
	}
}
