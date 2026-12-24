package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type server struct {
	db                                                           *pgxpool.Pool
	issuer, admin, client, secret, uuid, serviceUser, signingKey string
}

type result struct {
	status int
	body   any
}

func ok(v any) result                        { return result{200, v} }
func created(v any) result                   { return result{201, v} }
func failure(status int, code string) result { return result{status, map[string]string{"error": code}} }

var (
	invalid      = failure(400, "invalid_request")
	missing      = failure(404, "not_found")
	conflict     = failure(409, "already_exists")
	denied       = failure(403, "access_denied")
	unauthorized = failure(401, "invalid_token")
	unavailable  = failure(503, "temporarily_unavailable")
	done         = result{204, nil}
)

func id() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func required(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatal("missing ", key)
	}
	return v
}

func main() {
	// The scratch image has no shell or curl. Probe the same database-backed
	// endpoint used by external readiness checks without loading credentials.
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		client := &http.Client{Timeout: 2 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8080/healthz")
		if err != nil {
			log.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			log.Fatal(resp.Status)
		}
		return
	}

	ctx := context.Background()
	db, err := pgxpool.New(ctx, required("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	issuer := strings.TrimSuffix(required("OIDC_ISSUER"), "/")
	base, realm, found := strings.Cut(issuer, "/realms/")
	if !found || realm == "" {
		log.Fatal("expected Keycloak realm issuer")
	}
	s := server{
		db:          db,
		issuer:      issuer,
		admin:       base + "/admin/realms/" + realm,
		client:      required("GWA_RES_SVR_CLIENT_ID"),
		secret:      required("GWA_RES_SVR_CLIENT_SECRET"),
		uuid:        required("CLIENT_UUID"),
		serviceUser: required("SERVICE_ACCOUNT_SUB"),
		signingKey:  required("RPT_SIGNING_KEY"),
	}
	if len(s.signingKey) < 32 {
		log.Fatal("RPT_SIGNING_KEY must have at least 32 bytes")
	}
	_, err = db.Exec(ctx, `
 CREATE TABLE IF NOT EXISTS authz_state(tenant text PRIMARY KEY, data jsonb NOT NULL);
 CREATE TABLE IF NOT EXISTS uma_ticket(id uuid PRIMARY KEY,tenant text NOT NULL,expires timestamptz NOT NULL,requests jsonb NOT NULL);
 CREATE INDEX IF NOT EXISTS ticket_expiry ON uma_ticket(expires)`)
	if err != nil {
		log.Fatal(err)
	}
	seed := []byte("{}")
	if file := os.Getenv("INITIAL_STATE"); file != "" {
		seed, err = os.ReadFile(file)
		if err != nil {
			log.Fatal(err)
		}
		if err = json.Unmarshal(seed, &state{}); err != nil {
			log.Fatal(err)
		}
	}
	_, err = db.Exec(ctx, "INSERT INTO authz_state VALUES($1,$2) ON CONFLICT DO NOTHING", s.tenant(), seed)
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if db.Ping(r.Context()) != nil {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(204)
		}
	})
	mux.HandleFunc("/realms/"+realm+"/authz/protection/{path...}", s.serve)
	mux.HandleFunc("/admin/realms/"+realm+"/clients/"+s.uuid+"/authz/resource-server/{path...}", s.serve)
	mux.HandleFunc("POST /realms/"+realm+"/protocol/openid-connect/token", s.serve)
	log.Fatal((&http.Server{Addr: ":8080", Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second}).ListenAndServe())
}

func (s *server) tenant() string { return s.issuer + "#" + s.uuid }
func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	res := s.dispatch(r.WithContext(ctx))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.status)
	if res.body != nil {
		json.NewEncoder(w).Encode(res.body)
	}
}

func (s *server) dispatch(r *http.Request) result {
	ctx := r.Context()
	path := r.PathValue("path")
	if path == "" {
		if strings.HasSuffix(r.URL.Path, "/token") {
			return s.exchange(r)
		}
		return missing
	}
	who, res := s.authenticate(ctx, bearer(r))
	if res.status != 200 {
		return res
	}
	if who.Client != s.client || who.Sub != s.serviceUser {
		return denied
	}
	admin := strings.HasPrefix(r.URL.Path, "/admin/")
	if !admin && path == "permission" && r.Method == "POST" {
		return s.ticket(r)
	}
	var st state
	if r.Method == "GET" {
		if err := s.load(ctx, &st); err != nil {
			return dbError(err)
		}
		return st.route(r, admin, s.uuid)
	}
	if !admin && path == "permission/ticket" && r.Method == "POST" {
		var input grant
		if !decode(r, &input) || input.Requester == "" || strings.Contains(input.Requester, "/") || input.Requester == "." || input.Requester == ".." {
			return invalid
		}
		var user struct{ Username string }
		if !s.keycloak(ctx, s.admin+"/users/"+url.PathEscape(input.Requester), nil, bearer(r), &user) || user.Username == "" {
			return invalid
		}
		input.RequesterName = user.Username
		input.OwnerName = s.client
		return s.mutate(ctx, func(st *state) result { return st.addGrant(input) })
	}
	return s.mutate(ctx, func(st *state) result { return st.route(r, admin, s.uuid) })
}

func (s *server) mutate(ctx context.Context, apply func(*state) result) result {
	var st state
	// Serialize each tenant's mutations, including uniqueness checks and cascading removals.
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return dbError(err)
	}
	defer tx.Rollback(ctx)
	if err = tx.QueryRow(ctx, "SELECT data FROM authz_state WHERE tenant=$1 FOR UPDATE", s.tenant()).Scan(&st); err != nil {
		return dbError(err)
	}
	res := apply(&st)
	if res.status >= 300 {
		return res
	}
	if _, err = tx.Exec(ctx, "UPDATE authz_state SET data=$2 WHERE tenant=$1", s.tenant(), st); err != nil {
		return dbError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return dbError(err)
	}
	return res
}

func (s *server) load(ctx context.Context, st *state) error {
	return s.db.QueryRow(ctx, "SELECT data FROM authz_state WHERE tenant=$1", s.tenant()).Scan(st)
}

func dbError(err error) result {
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid
	}
	log.Printf("database failure: %v", err)
	return unavailable
}
