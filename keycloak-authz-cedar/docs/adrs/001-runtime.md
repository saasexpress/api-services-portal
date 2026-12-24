# 001 · Go and Cedar runtime

Accepted. The Portal needs dynamic resource, scope, client and membership checks in a single service.

* Use Go 1.26 with net/http, encoding/json, crypto/rand and the standard library HTTP client. Go's method and wildcard routing covers the required routes. A framework, separate routing package and UUID dependency would add maintenance without a required feature. The Dockerfile builds a static executable and copies the CA bundle into a non-root scratch image. It has no diagnostic shell.
* Use github.com/cedar-policy/cedar-go v1.9.5. Parse the embedded [named policies](../specs/policies.md) at startup. Go supplies typed facts from the current tenant and Keycloak identity. Evaluate all policies together once per resource and action so forbids take precedence and Cedar can identify every matching reason. This requires constructing entity and scope indexes for each snapshot, but eliminates per-grant authorization calls and Go-side permit aggregation. No request data is interpolated into policy text. This avoids maintaining a Rust bridge or a second service. There is no schema validation stage. Tests must cover isolation between principals, actions and resources.
* Use github.com/golang-jwt/jwt/v5 v5.4.0 for the short-lived HS256 RPT consumed by the Portal. A maintained JOSE implementation avoids hand-assembling token signatures. The separate issuer and secret limit this format to namespace switching. The service trusts only live Keycloak introspection for incoming access tokens. This adds a network dependency but avoids a second session and key cache.

The Cedar dependency brings github.com/go-json-experiment/json and golang.org/x/exp. They remain indirect implementation dependencies. Review go.mod and go.sum with each upgrade.
