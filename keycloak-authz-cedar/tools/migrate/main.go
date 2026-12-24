// Command migrate transfers the Portal's authorization data from Keycloak to Cedar.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const version = "aps-cedar/v1"
const usage = `Usage:
  migrate export -out FILE
  migrate validate -in FILE
  migrate import -in FILE [-apply [-replace -backup FILE]]

Export uses OIDC_ISSUER, CLIENT_UUID, GWA_RES_SVR_CLIENT_ID and
GWA_RES_SVR_CLIENT_SECRET. Import checks OIDC_ISSUER and CLIENT_UUID
and uses DATABASE_URL. Without -apply import only previews the operation.
Validate works offline. See tools/README.md for prerequisites and rollback.`

type archive struct {
	Format  string          `json:"format"`
	Issuer  string          `json:"issuer"`
	Client  string          `json:"clientUuid"`
	Created time.Time       `json:"created"`
	Notes   []string        `json:"notes,omitempty"`
	State   json.RawMessage `json:"state"`
}

func (a archive) tenant() string { return a.Issuer + "#" + a.Client }

func strict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func (a archive) validate() (state, error) {
	var s state
	u, err := url.Parse(a.Issuer)
	_, realm, found := strings.Cut(a.Issuer, "/realms/")
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") || !found || !identifier(realm) || !identifier(a.Client) {
		return s, errors.New("expected a Keycloak realm OIDC_ISSUER and valid CLIENT_UUID")
	}
	if a.Format != version || a.Created.IsZero() || len(a.State) == 0 || bytes.Equal(bytes.TrimSpace(a.State), []byte("null")) {
		return s, errors.New("missing state, creation time or invalid archive version")
	}
	if err = strict(a.State, &s); err != nil {
		return s, err
	}
	return s, s.validate()
}

// Use a private, exclusively created file. A failed write must not look like a successful backup.
func (a archive) save(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(a); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func load(path string) (archive, error) {
	var a archive
	b, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	if err = strict(b, &a); err != nil {
		return a, err
	}
	s, err := a.validate()
	if err == nil {
		fmt.Printf("Archive %s  %s\n", a.tenant(), s.summary())
	}
	return a, err
}

func applyImport(ctx context.Context, a archive, dsn string, apply, replace bool, backup string) error {
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer conn.Close(ctx)
	opts := pgx.TxOptions{}
	query := "SELECT data, data=$2::jsonb FROM authz_state WHERE tenant=$1"
	if apply {
		query += " FOR UPDATE"
	} else {
		opts.AccessMode = pgx.ReadOnly
	}
	tx, err := conn.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var current json.RawMessage
	var same bool
	err = tx.QueryRow(ctx, query, a.tenant(), a.State).Scan(&current, &same)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("no matching tenant, start Cedar once with the same issuer and client UUID first")
	}
	if err != nil {
		return err
	}
	if same {
		fmt.Println("Already imported. No changes.")
		return nil
	}
	previous := archive{Format: version, Created: time.Now().UTC(), Issuer: a.Issuer, Client: a.Client, State: current}
	existing, err := previous.validate()
	if err != nil {
		return fmt.Errorf("target state cannot be backed up safely: %w", err)
	}
	var count int
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM uma_ticket WHERE tenant=$1", a.tenant()).Scan(&count); err != nil {
		return err
	}
	fmt.Printf("Current %s  %s, %d temporary tickets to invalidate\n", a.tenant(), existing.summary(), count)
	if !apply {
		fmt.Println("Dry run. No writes.")
		if !existing.empty() {
			fmt.Println("Replacing the existing tenant requires -apply -replace -backup FILE.")
		}
		return nil
	}
	if !existing.empty() && (!replace || backup == "") {
		return errors.New("nonempty destination requires -replace -backup FILE")
	}
	if backup != "" {
		if err = previous.save(backup); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		fmt.Printf("Backup written to %s\n", backup)
	}
	if _, err = tx.Exec(ctx, "UPDATE authz_state SET data=$2 WHERE tenant=$1", a.tenant(), a.State); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM uma_ticket WHERE tenant=$1", a.tenant()); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Println("Import committed.")
	return nil
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	var in, out, backup string
	var apply, replace bool
	switch args[0] {
	case "export":
		flags.StringVar(&out, "out", "", "new private archive")
	case "import":
		flags.BoolVar(&apply, "apply", false, "write to PostgreSQL")
		flags.BoolVar(&replace, "replace", false, "replace a nonempty tenant")
		flags.StringVar(&backup, "backup", "", "new private backup archive")
		fallthrough
	case "validate":
		flags.StringVar(&in, "in", "", "archive to read")
	default:
		return errors.New(usage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || in == "" && out == "" || replace && backup == "" || !apply && (replace || backup != "") {
		return errors.New(usage)
	}
	issuer := strings.TrimSuffix(os.Getenv("OIDC_ISSUER"), "/")
	client := os.Getenv("CLIENT_UUID")
	if out != "" {
		a := archive{Format: version, Created: time.Now().UTC(), Issuer: issuer, Client: client, State: json.RawMessage("{}")}
		if _, err := a.validate(); err != nil {
			return err
		}
		s, notes, err := exportKeycloak(ctx, a, os.Getenv("GWA_RES_SVR_CLIENT_ID"), os.Getenv("GWA_RES_SVR_CLIENT_SECRET"))
		if err != nil {
			return err
		}
		a.Notes = notes
		a.State, err = json.Marshal(s)
		if err != nil {
			return err
		}
		if _, err = a.validate(); err != nil {
			return err
		}
		if err = a.save(out); err != nil {
			return err
		}
		fmt.Printf("Exported %s  %s\n", a.tenant(), s.summary())
		for _, note := range notes {
			fmt.Println(note)
		}
		return nil
	}
	a, err := load(in)
	if err != nil {
		return err
	}
	if args[0] == "validate" {
		return nil
	}
	if issuer != a.Issuer || client != a.Client {
		return errors.New("target OIDC_ISSUER or CLIENT_UUID does not match the archive")
	}
	return applyImport(ctx, a, os.Getenv("DATABASE_URL"), apply, replace, backup)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}
