# Portal Go backend

This branch is an incremental replacement based on dev. Go is the only Portal API server. The Vite frontend serves UI pages and assets through the Go proxy. Keycloak issues identity tokens. By default it also provides authorization. Set `AUTHZ_ISSUER` to the Cedar realm URL, for example `http://aps-cedar:8080/realms/master`, to route UMA and resource authorization to Cedar. Keycloak still manages users, groups, login and client registration. There is no Keystone fallback. Unsupported operations return HTTP 501. See [coverage](docs/coverage.md) before deploying.

## Run locally

From the repository root, use the existing local Compose configuration.

```sh
docker compose build portal-ui apsportal
docker compose up -d
curl -fsS http://localhost:3000/health
```

Open [the Portal](http://oauth2proxy.localtest.me:4180) through OAuth2 Proxy for login. The Go service uses DATABASE_URL or the existing KNEX_HOST, KNEX_PORT, KNEX_USER, KNEX_PASSWORD and KNEX_DATABASE variables. Configure OIDC_ISSUER, OIDC_CLIENT_ID, JWKS_URL, EXTERNAL_URL, GWA_API_URL, KONG_URL, GWA_PROD_ENV_SLUG, GWA_RES_SVR_CLIENT_ID and GWA_RES_SVR_CLIENT_SECRET as in the local stack.

Set PORTAL_JWKS_ORIGINS to a comma-separated list of exact trusted origins for managed JWKS clients. An empty list disables URL registration. Local Compose uses the Cypress key server. Restrict production origins to trusted HTTPS services. KONG_LIMIT_REDIS_HOST and KONG_LIMIT_REDIS_PASSWORD configure Kong Redis rate limits. Keep these credentials server-side.

PORTAL_UI_URL points at the Vite static server. QUERY_DIR defaults to ../authz/graphql-whitelist when running from backend. The image sets it to /queries. FEED_ADDR is disabled by default. Compose sets PORTAL_ADDR to :3002 and publishes that listener on host port 3000. OAuth2 Proxy uses port 3002 internally. The browser calls the API on the same origin. The private FEED_ADDR listener on container port 3000 additionally accepts trusted feed writes without authenticating callers. Never publish that port or use it on an untrusted network. Local Compose is intended for development only.

SDX_KONG_ADMIN_URL points to the internal SDX Kong control plane. PROVISIONER_URL handles asynchronous connection changes. SDX_PROVISIONER_CLIENT_ID identifies the Keycloak client permitted to submit linked R1 onboarding requests after the organization permission check. Configure EMAIL_ENABLED, EMAIL_HOST, EMAIL_PORT, EMAIL_FROM and APS_ONBOARDING_EMAIL for notifications. The local relay is Mailpit.

## Check compatibility

```sh
cd services/backend
go test ./...
go vet ./...
TEST_DATABASE_URL="$DATABASE_URL" go test -count=1 ./internal/data
```

The optional database tests expect the local seed data and permission to create temporary tables. The workflow test clones table definitions into the connection’s temporary schema to isolate its writes. Cypress scenarios use shared state. Start with a fresh, isolated Compose project and wait for feeder-seeding to finish. From the repository root, use the existing runner.

```sh
docker compose --profile testsuite run --rm --no-deps \
  --entrypoint /e2e/node_modules/.bin/cypress cypress run \
  --headless --browser electron --config-file cypress.config.ts \
  --env TransferProtocol=http,ASTRA_SCAN_ENABLED=false
```

To run just the API key workflow, append `--spec 'cypress/tests/01-api-key/*.ts'` to the Cypress command. Keep the specs in a single runner so the generated credential fixtures survive between them. This workflow is a subset of the full regression suite.

## Move an existing database

The [migration CLI](../../tools/migrate/) has its own Go module. Run its tests with `(cd tools/migrate && go test ./...)` from the repository root.

An in-place switch needs no schema conversion. Take a backup first. For a separate database, create a fresh target with an empty public schema owned by the migration role. Use a trusted source containing only the Portal in public. Stop source writers before the final copy. Set SOURCE_DATABASE_URL and DATABASE_URL in the environment without putting their values in shell history. Use explicit sslmode=disable only for an isolated local database. For TLS, the child tools use verify-full and require trusted certificates.

```sh
docker build -f services/backend/Dockerfile --target migration -t portal-migrate .
docker run --rm -e SOURCE_DATABASE_URL -e DATABASE_URL portal-migrate
docker run --rm -e SOURCE_DATABASE_URL -e DATABASE_URL portal-migrate -apply
```

Use a network on which both hosts resolve. The default migration image uses PostgreSQL 14. Override PG_VERSION at build time for another matching server major. Preview writes a temporary local snapshot and checks the target and source tables. Apply takes a new snapshot and restores in a single transaction. Ensure space for the archive. Check row counts, joins and sequence values, then grant the runtime role access and point Go at the target. Keep the source for rollback. Any writes after switching will need reconciliation before rolling back. Keycloak, Kong and external object storage are separate systems and are not copied.

[Architecture decisions](docs/adrs/)
