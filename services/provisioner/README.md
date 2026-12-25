# SDX provisioner

Run `docker compose up --build provisioner` from the repository root. For direct development, configure the environment and key paths as in [local Compose](../../docker-compose.yml) and run `go run ./cmd/provisioner` here. The binary embeds its OpenAPI documents and Cedar policies.

| Listener | Default port | Operations |
| --- | --- | --- |
| Internal | `PORT=3000` | Connections, defaults, validation, gateway patterns, resources, keys, runtime certificates and onboarding completion |
| Partner | `PARTNER_PORT=3001` | Resource discovery, integration status, allowed services and access requests |

Both listeners serve `/health`, `/docs/`, `/docs/openapi.json` and `/docs/openapi.yaml`. API paths start with `/v1`. Keep the internal port and the Portal feed on trusted networks. The partner API verifies RS256 bearer tokens using `PARTNER_JWT_ISSUER`, `PARTNER_JWT_AUDIENCE`, `PARTNER_JWT_JWKS_URL` and optional `PARTNER_JWT_REQUIRED_SCOPE`. HTTP key discovery is limited to test and development.

Set `ENVIRONMENTS_CONFIG_FILE` to the mounted environment JSON and `FEED_URL` to the private Portal feed base, including `/feed`. OAuth clients use the existing APS, SDX, CSS and GWA environment prefixes and private JWK files. GWA resolves its URL and token endpoint per environment. See the [R1 configuration notes](../../provisioner-api/README.md#sdx-r1-security-configuration).

Run `go test ./...` and `go vet ./...` here. Tests use local HTTP servers and generated keys. The original TypeScript package remains available for Cypress helpers, data fixes and contract comparisons. Neither Go image needs Node.js.
