package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/controllers"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func endpoint(key string) *url.URL {
	raw := os.Getenv(key)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		log.Fatal("invalid ", key)
	}
	return u
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := data.Open(ctx)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer store.Close()
	dir := os.Getenv("QUERY_DIR")
	if dir == "" {
		dir = "../authz/graphql-whitelist"
	}
	docs, err := controllers.LoadQueries(dir)
	if err != nil || len(docs) == 0 {
		log.Fatal("cannot load GraphQL allowlist: ", err)
	}
	app := controllers.Server{Directory: store, Queries: docs, UI: endpoint("PORTAL_UI_URL"), Auth: business.NewAuth(os.Getenv("OIDC_ISSUER"), os.Getenv("JWKS_URL"), os.Getenv("OIDC_CLIENT_ID"), os.Getenv("GWA_RES_SVR_CLIENT_ID")), Gateway: endpoint("GWA_API_URL")}
	app.Auth.CLIClient = os.Getenv("GWA_CLI_CLIENT_ID")
	var authzIssuer string
	if u := endpoint("AUTHZ_ISSUER"); u != nil {
		authzIssuer = u.String()
	}
	app.Gateways = business.Gateways{Store: store, KC: data.Keycloak{AuthzIssuer: authzIssuer, Issuer: os.Getenv("OIDC_ISSUER"), Client: os.Getenv("GWA_RES_SVR_CLIENT_ID"), Secret: os.Getenv("GWA_RES_SVR_CLIENT_SECRET"), Gateway: os.Getenv("GWA_API_URL"), Kong: os.Getenv("KONG_URL")}}
	addr := os.Getenv("PORTAL_ADDR")
	if addr == "" {
		addr = ":3000"
	}
	public := app.Handler()
	server := http.Server{Addr: addr, Handler: public, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	var feed *http.Server
	if addr := os.Getenv("FEED_ADDR"); addr != "" {
		// Internal clients use a shared base URL for both Portal and feed calls.
		internal := http.NewServeMux()
		internal.Handle("/feed/", controllers.FeedHandler(store))
		internal.Handle("/", public)
		feed = &http.Server{Addr: addr, Handler: internal, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			if err := feed.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
	}
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if feed != nil {
		if err := feed.Shutdown(timeout); err != nil {
			log.Print(err)
		}
	}
	if err := server.Shutdown(timeout); err != nil {
		log.Print(err)
	}
}
