// Command migrate copies the Keystone public schema into a fresh Portal database.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
)

func main() {
	apply := flag.Bool("apply", false, "restore into an empty target (default: inspect only)")
	flag.Parse()
	if err := run(context.Background(), *apply); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, apply bool) error {
	dir, err := os.MkdirTemp("", "portal-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	archive := filepath.Join(dir, "portal.dump")
	list := filepath.Join(dir, "restore.list")
	src, dst := os.Getenv("SOURCE_DATABASE_URL"), os.Getenv("DATABASE_URL")
	if src == "" || dst == "" {
		return fmt.Errorf("set SOURCE_DATABASE_URL and DATABASE_URL")
	}
	target, err := pgx.Connect(ctx, dst)
	if err != nil {
		return fmt.Errorf("cannot connect to target")
	}
	defer target.Close(ctx)
	var empty bool
	if err = target.QueryRow(ctx, `select to_regnamespace('public') is not null and not exists(select from pg_class where relnamespace='public'::regnamespace) and not exists(select from pg_proc where pronamespace='public'::regnamespace) and not exists(select from pg_type where typnamespace='public'::regnamespace)`).Scan(&empty); err != nil {
		return err
	}
	if !empty {
		return fmt.Errorf("target must have an empty public schema")
	}
	// Pass the libpq connection string through the child environment, never argv.
	command := func(db, program string, args ...string) ([]byte, error) {
		cfg, err := pgx.ParseConfig(db)
		if err != nil {
			return nil, fmt.Errorf("invalid database URL")
		}
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PGHOST=" + cfg.Host, fmt.Sprintf("PGPORT=%d", cfg.Port), "PGUSER=" + cfg.User, "PGPASSWORD=" + cfg.Password, "PGDATABASE=" + cfg.Database}
		if cfg.TLSConfig == nil {
			cmd.Env = append(cmd.Env, "PGSSLMODE=disable")
		} else {
			cmd.Env = append(cmd.Env, "PGSSLMODE=verify-full")
		}
		cmd.Stderr = os.Stderr
		return cmd.Output()
	}
	if _, err = command(src, "pg_dump", "--format=custom", "--schema=public", "--no-privileges", "--file", archive); err != nil {
		return err
	}
	toc, err := command(dst, "pg_restore", "--list", archive)
	if err != nil {
		return err
	}
	selected, count, err := restorePlan(toc)
	if err != nil {
		return err
	}
	fmt.Printf("Portal snapshot contains %d tables\n", count)
	if !apply {
		fmt.Println("Preview only. Use -apply to restore.")
		return nil
	}
	if err = os.WriteFile(list, selected, 0600); err != nil {
		return err
	}
	_, err = command(dst, "pg_restore", "--use-list", list, "--no-owner", "--no-privileges", "--single-transaction", "--exit-on-error", "--dbname", target.Config().Database, archive)
	if err == nil {
		fmt.Println("Restore committed")
	}
	return err
}

// restorePlan retains pg_restore ordering and leaves the target public schema intact.
func restorePlan(toc []byte) ([]byte, int, error) {
	var selected bytes.Buffer
	tables := map[string]bool{}
	for _, line := range strings.Split(string(toc), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[3] == "TABLE" && fields[4] == "public" {
			tables[fields[5]] = true
		}
		if strings.Contains(line, " SCHEMA - public ") || strings.Contains(line, " COMMENT - SCHEMA public ") {
			continue
		}
		fmt.Fprintln(&selected, line)
	}
	for _, name := range []string{"User", "Application", "Environment", "Organization", "Product", "ServiceAccess", "AccessRequest"} {
		if !tables[name] {
			return nil, 0, fmt.Errorf("source is missing Portal table %s", name)
		}
	}
	return selected.Bytes(), len(tables), nil
}
