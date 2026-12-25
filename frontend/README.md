# Portal frontend

The Portal runs as a React 18 and TypeScript application built with Vite. Its public entry point is [OAuth2 Proxy](http://oauth2proxy.localtest.me:4180). Keycloak signs users in, Go handles the API and proxies UI routes, and the internal portal-ui container serves the compiled files. No Next.js server, service account token or database connection is required in the frontend.

## Local stack

Use the Portal’s normal local environment and database setup. From the repository root run

```sh
docker compose build portal-ui apsportal
docker compose up -d
```

When replacing a running development stack, recreate oauth2-proxy so it reads the updated assets rule. The browser calls /about, /admin, /gql/api, /ds/api and /gw/api on its own origin. Go serves only the configured UI routes through PORTAL_UI_URL. The private feed listener must stay internal.

## Frontend development

Use Node 22.12 or newer on the Node 22 line and run these commands in frontend.

```sh
npm ci
npm test
npm run dev
```

The Vite server proxies API calls to http://localhost:3000 by default. Set PORTAL_PROXY to override that development target. Use the Compose entry point for Keycloak login and full regression testing because the OAuth callback and cookies belong to its hostname. Set VITE_GRAFANA_URL at build time to enable the configured metrics link. Compose maps the existing NEXT_PUBLIC_GRAFANA_URL setting to that build argument. All VITE_ settings are public.

## Routes and contracts

Each TSX file below src/pages is a lazy route. An index file maps to its parent and bracketed segments map to route parameters. Permission and navigation metadata use the bracketed form. The Go UI path list must also include any newly introduced top-level prefix. Reloading a deep link requests the application shell. Missing fingerprinted assets return HTTP 404.

Use queries from the Portal allowlist without reformatting template contents. The production checks build the app, compare emitted GraphQL templates with the allowlist in the parent repository, verify asset references and check [decision records](docs/adrs) for each direct dependency. The [Go backend guide](../services/backend/README.md) describes the full Cypress invocation. Use a fresh, seeded environment and one runner for the stateful specs.

The [SDX brochure](https://github.com/bcgov/aps-devops/tree/8e5454104c85b38055b7d0394db06846df29f77c/sdx/brochure-ui) informed the provincial header, navigation, BC Sans typography and page layout. The frontend adapts existing Portal forms and workflow components while preserving their browser contracts.
