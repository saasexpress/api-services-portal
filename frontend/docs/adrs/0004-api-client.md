# 4. Keep the existing GraphQL documents and query cache

Accepted on 2026-12-24.

The Go server checks complete query strings against the existing allowlist. Use graphql-request and its graphql peer for document construction, variables and response errors. Do not change whitespace inside query templates during formatting. Use the browser fetch API for REST, session lookup and gateway switching. OAuth2 Proxy and Keycloak perform login. The browser uses the current origin without storing a bearer token or forwarding an internal API hostname.

Keep react-query 3 for cached reads, request invalidation, mutations and infinite lists. Moving to TanStack Query 5 changes signatures, cache keys and callback behavior across the application. Review that upgrade separately after characterizing invalidation on gateway switches. react-error-boundary isolates failing data panels and React Router handles page errors. Components previously populated by server prefetch need an explicit loading state or a Suspense boundary.
