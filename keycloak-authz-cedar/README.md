# Keycloak Authz Cedar

Go service for the APS Portal's Gateway Services resource server. PostgreSQL stores authorization data. Cedar evaluates access. Keycloak remains the issuer, user and group directory, and OAuth client registry.

## Authorization model

The engine evaluates [nine named Cedar policies](docs/specs/policies.md) together. Ownership, approved tickets, UMA users and clients, and linked scope permissions can each grant access. A resource must declare the requested scope. Management requires a separate service account and client check. Go supplies typed entities from PostgreSQL and Keycloak and formats the resulting permissions for the Portal.

To change a rule, edit its file in [src/policies](src/policies/), run `go test ./...`, then rebuild the service. The filename identifies the policy in Cedar diagnostics. Existing authorization state and migration archives use the same format.

## Run locally

Follow the [Portal setup](../README.md#local-deployment) to build the Gateway Admin API image. From the Portal repository root, start the stack with `docker compose up -d --build`. To run only the dependencies for the authorization tests, use the following commands from this directory.

```sh
(cd .. && docker compose up -d --build keycloak authz-cedar)
curl -f http://127.0.0.1:9082/healthz
curl -f http://keycloak.localtest.me:9081/auth/realms/master/.well-known/openid-configuration
(cd tests && npm ci && npm test)
```

Wait for both probes to succeed. Tests require Node 22.13+ or 24 on a POSIX host and the disposable local realm. They use live credentials and modify authorization records. The API checks need no browser. For the additional browser login check, start the Portal and OAuth2 Proxy, then run the following from this directory with Chrome installed.

```sh
(cd tests && PORTAL_URL=http://oauth2proxy.localtest.me:4180 CHROME_BIN=/usr/bin/google-chrome npm test)
```

The Portal's normal image build may require its private npm token. The local Portal configuration uses `http://127.0.0.1:9082` on the host and `http://authz-cedar:8080` in Compose.

The local seed preserves the checked-in realm's resource, scope, user and group IDs. Regenerate it after changing that fixture.

```sh
dir=../local/keycloak
python3 src/seed.py < "$dir/master-realm.json" > "$dir/cedar-seed.json"
```

Seed data is inserted only for a new issuer and client UUID. Regenerating it never overwrites live changes. The fixture converter handles the local export only. Use the [migration CLI](tools/README.md) for live Keycloak export, validation, preview, apply and rollback. **Existing installations need a data migration before cutover.** Inventory current resources, direct tickets, client policies and group associations, preserve their IDs, and compare decisions with Keycloak in staging. No background synchronization occurs. Clear the Portal’s `AUTHZ_BASE_URL` and the Gateway Admin API’s `AUTHZ_SERVER_URL` together to restore Keycloak routing. Reconcile intervening changes before rollback.

## Standalone service

```sh
go test ./...
go vet ./...
docker build -t keycloak-authz-cedar .
docker run --rm --env-file ./authz.env -p 127.0.0.1:9082:8080 keycloak-authz-cedar
```

Supply the following settings in a private environment file. Use addresses reachable from inside the container. For an optional seed, mount the file read-only and set its container path.

| Variable | Meaning |
| --- | --- |
| DATABASE_URL | PostgreSQL connection URI with schema creation and read/write rights |
| OIDC_ISSUER | Exact Keycloak token issuer ending in /realms/{realm} |
| GWA_RES_SVR_CLIENT_ID, GWA_RES_SVR_CLIENT_SECRET | Confidential resource server credentials for introspection and client credentials |
| CLIENT_UUID | Keycloak internal ID of that client |
| SERVICE_ACCOUNT_SUB | Keycloak user ID of its service account, with user and group read access |
| RPT_SIGNING_KEY | Independent random secret of at least 32 bytes |
| INITIAL_STATE | Optional path to trusted JSON conforming to the Go state type |

Use TLS and managed secrets outside local development. Keep Cedar private to the Portal. Set the Gateway Admin API resourceAuthServer serverUrl to the service root with a trailing slash (the local entrypoint uses AUTHZ_SERVER_URL). Keep its identity server on Keycloak. Configure the Portal's `AUTHZ_BASE_URL` to the service root, without a realm suffix. Leave the OIDC issuer, JWKS, OAuth proxy and Keycloak URL in place. The embedded RPT is for the Portal's namespace switch only. It cannot be used as a Keycloak session.

See [the Portal regression report](docs/regression.md), [requirements](docs/specs/portal.md), [runtime decisions](docs/adrs/001-runtime.md), [persistence](docs/adrs/002-storage.md) and [test decisions](docs/adrs/003-tests.md).
