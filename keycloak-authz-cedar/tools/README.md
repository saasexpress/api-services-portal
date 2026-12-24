# Migrate Portal authorization data

Run these commands from `keycloak-authz-cedar` with Go 1.26. The CLI reads the live Keycloak Admin and Protection APIs and writes one matching Cedar tenant in PostgreSQL. Login, credentials, user accounts and group memberships stay in Keycloak.

```sh
go build -o /tmp/aps-authz-migrate ./tools/migrate
/tmp/aps-authz-migrate --help
```

## Prepare

1. Test with a staging copy. Start Cedar once against the target database to create its schema and tenant. Leave the Portal pointed at Keycloak until verification succeeds.
2. Set `OIDC_ISSUER` to the same Keycloak realm URL used by Cedar, including any `/auth` prefix. Set `CLIENT_UUID` to the internal Keycloak ID of the resource server. Both must match the target tenant exactly.
3. For export, set `GWA_RES_SVR_CLIENT_ID` and `GWA_RES_SVR_CLIENT_SECRET` to that server's confidential client credentials. It needs UMA protection and read access to the realm's clients, authorization policies and their associations. For import, set `DATABASE_URL` to a PostgreSQL URI with SELECT and UPDATE on `authz_state` and SELECT and DELETE on `uma_ticket`. The CLI never needs the RPT signing key.
4. Use trusted endpoints and inject secrets through the environment. Use HTTPS and a TLS-verified database outside local development. Keep the following files in a private directory outside source control. They contain usernames, identifiers and effective authorization data. Protect backups like the database itself.
5. Pause changes to source permissions, policies, clients, resources and group structure. Export spans multiple paginated HTTP requests and cannot acquire a consistent Keycloak database snapshot. Quiesce the target before applying, including UMA ticket issuers.

## Export and review

```sh
umask 077
work=$(mktemp -d)
/tmp/aps-authz-migrate export -out "$work/keycloak.json"
/tmp/aps-authz-migrate validate -in "$work/keycloak.json"
/tmp/aps-authz-migrate import -in "$work/keycloak.json"
```

Export requires a new file. Review the printed counts, the archive's `notes` and the mapping rules below. Validation is offline. Import defaults to a read-only preview and shows current counts and outstanding temporary tickets. A successful validation confirms structural compatibility only. Compare known allow and deny cases before switching traffic. Use archives only from a trusted source.

## Apply

Choose the command matching the preview. When Cedar has no resources, scopes, policies or grants, run

```sh
/tmp/aps-authz-migrate import -in "$work/keycloak.json" -apply -backup "$work/before.json"
```

For a pre-seeded or populated tenant, replacement **discards destination-only changes**. Once those differences are reconciled, run

```sh
/tmp/aps-authz-migrate import -in "$work/keycloak.json" -apply -replace -backup "$work/before.json"
```

The CLI locks the row and rechecks its contents. It requires a fresh backup path before replacing a nonempty tenant and refuses to overwrite any existing file. The state change and invalidation of that tenant's temporary UMA exchange tickets commit together. An identical JSONB state is a no-op and does not create a backup. Other tenants remain untouched.

Run the dry run again and expect `Already imported`. Verify a known direct grant, pending denial, group membership, service-account policy and revoked grant against the target. Then configure the Portal's `AUTHZ_BASE_URL` and the Gateway Admin API's `AUTHZ_SERVER_URL` (with a trailing slash) and verify namespace selection and REST access. Keep Keycloak as the login issuer.

## Roll back

Keep writes paused. If the apply created a backup, inspect it before restoring. A restore preserves the current target in another fresh archive.

```sh
/tmp/aps-authz-migrate import -in "$work/before.json"
/tmp/aps-authz-migrate import -in "$work/before.json" -apply -replace -backup "$work/after.json"
```

Clear both authorization overrides to route back to Keycloak. Reconcile changes made since cutover before accepting writes. No reverse synchronization is provided. Temporary exchange tickets must be reissued after a change.

## Compatibility and safety requirements

| ID | Behavior |
| --- | --- |
| M1 | Export the chosen ENFORCING, AFFIRMATIVE resource server with a client-credentials token. Follow collection pages to exhaustion, abort on duplicate pages, retry an expired token once and reject HTTP redirects. |
| M2 | Preserve IDs for resource-server-owned resources, registered scopes, granted and pending direct tickets, group/user/client policies, scope permissions and UMA client policies. Resolve admin client UUIDs to the public client IDs used by Keycloak token claims. Preserve explicit group IDs and positive, single-policy scope associations. An empty resource list on a scope permission means all resources declaring the scope. |
| M3 | Keycloak also represents granted user tickets as UUID-named UMA policies. Collapse only matches on owner, resource, username and every granted scope, recording each companion policy ID in the export notes. Migrating both representations would let access survive ticket revocation. Exclude the default role and resource permission only for the recognized unscoped default resource type and report them. |
| M4 | Reject unsupported or ambiguous policy types, negative logic, nested group expansion, arbitrary resource attributes, independent UMA user policies, multiple policy dependencies, user-owned resources and broken references. Resolve errors at the source or review a dedicated conversion before cutover. The CLI targets the Portal's contract, not a complete Keycloak realm migration. |
| M5 | Use a versioned JSON archive with exact issuer and client binding. Reject unknown archive fields, invalid references and duplicate IDs. Write new files privately with mode 0600. Dry runs never modify PostgreSQL. Applying an identical archive is idempotent. A nonempty destination requires explicit replacement and backup. |

## Dependency decision

Accepted for the CLI. Use the service's existing Go module and pgx/v5 for a single PostgreSQL connection, a read-only preview and a transaction with a tenant row lock. Posting records individually through the compatibility API would regenerate IDs and expose partially migrated grants. Direct database access couples this CLI to `src/state.go` and the schema in `src/main.go`. Keep the versioned wire model and tests aligned with those files. Go's standard library supplies flags, HTTP, JSON, file handling and tests. No additional modules, identity SDK or database tools are required.

## Tests

```sh
go test ./tools/migrate
go vet ./tools/migrate
MIGRATE_TEST_DATABASE_URL="$DISPOSABLE_POSTGRES_URI" go test -count=1 ./tools/migrate
```

The optional PostgreSQL test creates and drops a unique schema in a disposable database. Its role needs schema creation permission. The regular suite exercises paginated Keycloak responses, policy associations, client mapping, grant deduplication, archive safety and rejection of unsupported data. The live migration was also exercised with the Portal development realm on Keycloak 26.3.3 and PostgreSQL 17.
