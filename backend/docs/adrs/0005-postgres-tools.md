# 5. Use PostgreSQL native utilities for offline migration

Accepted. The Go CLI orchestrates pg_dump and pg_restore from the official PostgreSQL image. Use the same major version as the source and target in local Compose. The version 17 restore client attempts to set transaction_timeout, which PostgreSQL 14 rejects.

A custom-format snapshot includes sequence state, relationships and indexes. Restoring it in one transaction allows PostgreSQL to order dependent objects and roll back on failure. A custom row copier would need its own dependency planner and sequence synchronization. Require a fresh target public schema. Exclude ownership, ACLs and recreation of public. The deployment owner must configure grants separately. Only migrate a trusted Portal source because a dump includes executable database objects.
