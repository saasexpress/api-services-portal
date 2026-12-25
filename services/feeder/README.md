# Portal feeder

Run `docker compose up --build feeder` from the repository root. To run the Go binary directly, set `DESTINATION_URL` to the private Portal listener and `WORKING_PATH` to a writable directory, then run `go run ./cmd/feeder` here. The listener binds to `FEEDER_HOST` on port 6000. Keep it on a trusted network. Feed writes require no login.

| Request | Behavior |
| --- | --- |
| `GET /health` | Returns `up` |
| `POST /push` | Accepts a multipart `yaml` file containing one or more entity and record documents, plus optional `content` for the first record |
| `GET /sync/{source}` | Starts a background run for `kong`, `ckan`, `ckan_org` or `prometheus` |
| `PUT /forceSync/kong/{scope}/{key}` | Synchronizes a consumer or namespace on all configured control planes |
| `PUT /forceSync/ckan/dataset/{key}` | Fetches a single dataset |
| `GET /replay/` or `GET /replay/{source}` | Replays recorded writes from `WORKING_PATH/feeds.log` |

Set `KONG_ADMIN_URL` to one or more comma-separated admin URLs, `CKAN_URL` to the catalog base URL and `PROM_URL` to the Prometheus base URL. Enable background jobs with `SCHEDULE=true`. Set `LOG_FEEDS=true` to record sync writes. Restrict access to the resulting file. Plugin credentials are masked before logging and delivery.

A namespace sync keeps the union of Kong service and route IDs. Cleanup runs only after all control planes and Portal writes succeed. The Go service collects pages in memory. It does not use the previous JavaScript page cache.

Run `go test ./...` and `go vet ./...` here. The masking tests use the shared cases under `internal/mask`.
