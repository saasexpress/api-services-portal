# Portal database migration

Run `go test ./...` here. With PostgreSQL client tools installed, set `SOURCE_DATABASE_URL` and `DATABASE_URL` and run `go run .` to preview the source schema. The `-apply` flag restores a fresh snapshot into an empty target. See the [migration guide](../../services/backend/README.md#move-an-existing-database) for container builds and cutover checks.
