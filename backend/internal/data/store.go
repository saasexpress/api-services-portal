package data

import (
	"context"
	"net"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ *pgxpool.Pool }

func Open(ctx context.Context) (*Store, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("KNEX_HOST"), os.Getenv("KNEX_PORT")), User: url.UserPassword(os.Getenv("KNEX_USER"), os.Getenv("KNEX_PASSWORD")), Path: "/" + os.Getenv("KNEX_DATABASE")}
		dsn = u.String()
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &Store{pool}, nil
}

type Organization struct {
	Name        string  `json:"name"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
}

type Unit struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

func (s *Store) Organizations(ctx context.Context) ([]Organization, error) {
	rows, err := s.Query(ctx, `SELECT name,title,description FROM "Organization" ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Organization])
}

func (s *Store) Units(ctx context.Context, name string) ([]Unit, error) {
	var id int
	err := s.QueryRow(ctx, `SELECT id FROM "Organization" WHERE name=$1`, name).Scan(&id)
	if err != nil {
		return nil, err
	}
	rows, err := s.Query(ctx, `SELECT u.name,u.title FROM "OrganizationUnit" u JOIN "Organization_orgUnits_many" j ON u.id=j."OrganizationUnit_right_id" WHERE j."Organization_left_id"=$1 ORDER BY u.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Unit])
}
