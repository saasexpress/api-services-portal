# 002 · PostgreSQL and pgx

Accepted. APS needs durable IDs, atomic grant changes and one-time UMA tickets across instances.

Use PostgreSQL 17 locally and github.com/jackc/pgx/v5 v5.13.0 with pgxpool. Native JSONB handling, context cancellation, transactions and connection pooling cover the service's needs. An ORM would add mapping overhead for this small schema. pgpassfile and pgservicefile handle PostgreSQL connection settings, puddle provides pooling, and golang.org/x/sync and x/text support the driver stack. All are indirect dependencies pinned in go.mod.

Keep a JSONB snapshot per issuer and resource server UUID. Lock this row with SELECT FOR UPDATE for each change. The approach makes cascades and uniqueness checks atomic and keeps initial import simple. It serializes mutations per tenant and reads a full snapshot on each request. Benchmark representative tenant sizes before production rollout and normalize large collections if latency or lock wait warrants it.

Store expiring ticket requests separately. DELETE RETURNING consumes a ticket at most once, and issuance removes expired records. Evaluation uses current grants rather than copying authority into a ticket. A failed exchange can require a new ticket. The service creates tables on startup and needs DDL privileges on a fresh database. The local Compose volume is separate from Keycloak's database.
