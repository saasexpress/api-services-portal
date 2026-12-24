# Portal authorization requirements

The compatibility target is the Portal's configured Gateway Services resource server. Paths below use **P** for `/realms/{realm}/authz/protection`, **T** for `/realms/{realm}/protocol/openid-connect/token` and **A** for `/admin/realms/{realm}/clients/{client UUID}/authz/resource-server`. Scenario numbers follow [portal.spec.js](../../tests/portal.spec.js) in file order.

See [D1–D4](policies.md) for the decision rules, trusted inputs, policy IDs and isolation requirements.

## Identity and routing

* **I1** Keep OIDC discovery, login, token exchange for identity, refresh, JWT verification, client credentials, client registration and directory administration on Keycloak. With AUTHZ_BASE_URL set, route the configured Portal issuer's Gateway Services UMA requests, permission tickets, admin authorization calls and REST enforcer to Cedar. Preserve Keycloak discovery for other credential profiles. The Portal constructs the UMA endpoints locally and retains the Keycloak token endpoint separately. With the override unset, retain legacy routing. Sources include keycloak-api.ts, Common.ts, auth-tsoa.ts, authz-endpoint.ts and temporary-identity.ts. Scenarios 1, 7 and 10.
* **I2** Introspect bearer tokens on Keycloak, require active, unexpired access tokens from the configured issuer with a subject and client ID. Require both configured client ID and service-account subject for P and A. Reject invalid tokens with 401, ordinary users on management routes with 403, and failed introspection with 503. Restrict routing to one realm and internal client UUID per deployment. Never use a local RPT to log in. Scenario 1.
* **I3** Resolve requester usernames by Keycloak user ID when creating grants. Resolve current group IDs at decision time for group policies. Keycloak manages memberships. The Portal supplies each hierarchy branch explicitly with extendChildren false. Scenarios 3 and 6.

## API and workflow matrix

| ID | Portal source and scenario | Required behavior |
| --- | --- | --- |
| R1 | resource-registration-service, create-namespace, namespace-details, migrationV1, OrgAuthzService · 2, 7, 8 | POST P/resource_set accepts name, displayName, type, uris, icon_uri, owner, ownerManagedAccess and resource_scopes as names. Return _id, owner and scope objects with stable IDs. Default owner to client UUID. Reject duplicate names with 409. Allow empty scopes for subsystem and runtime records. |
| R2 | get-namespaces, Namespace, get-namespace-permissions · 2, 7 | GET P/resource_set returns IDs, or full records for deep=true. Filter by name substring or exactName, type, owner, uri and scope. Apply first and max after filtering. GET by /{id} returns details. Missing IDs return 404. |
| R3 | create-namespace-sdx, UMAResourceSet · 2, 7, 9 | PUT P/resource_set/{id} accepts scopes as names and updates metadata without changing resource or retained scope IDs. Remove stale bindings when scopes disappear. DELETE cascades to grants, UMA policies and resource-specific permissions. |
| G1 | UMAPermissionTicket, ns-uma-perm-access, migrate-user · 3, 4, 7 | POST P/permission/ticket creates one pending or granted row per resource, requester and registered scopeName. GET by ID or list with resourceId, requester, owner, scopeId, granted, first, max and returnNames. Include resourceName, requesterName, ownerName, scopeName and stable scope ID even when names are omitted from the query. Support migration by listing by requester and copying missing grants. |
| G2 | approvePermissions, createOrUpdatePermission, revokeAssignedScopes · 3, 7 | PUT the collection with the row ID, resource, requester, scopeName and granted flag. Never change the target by update. DELETE /{id} revokes. Pending and revoked grants confer no access. |
| T1 | Common, get-namespaces, SDX list filtering · 3, 4, 7 | POST P/permission with a nonempty array of resource_scopes and optional resource_id returns an opaque one-use ticket with a 60 second lifetime. POST T with bearer subject, ticket, submit_request=false and response_mode=permissions returns matching rsid, rsname and granted scopes across resources. Requests match any requested scope. Reject replay or expiry with 400. Empty access returns 403, mapped to an empty list by the Portal. |
| T2 | auth-tsoa, auth-sdx-middle · 2, 4, 5, 6, 7 | POST T with resource server Basic credentials, audience, subject_token, permission=resource#scope and response_mode=permissions checks exactly the requested action. The Portal resolves organization, gateway, connection, pattern and subsystem names and handles alternative scopes. Deny missing grants with 403. |
| T3 | temporary-identity.switchTo · 4 | POST T with Basic credentials, audience, subject_token and a resource name or ID returns a signed access_token containing authorization.permissions with all permitted scopes on that resource. Expiry is bounded by 60 seconds and the subject expiry. User login grants remain on Keycloak. |
| U1 | UMAPolicy, ns-uma-policy-access, create-service-account, delete-access, report/data/ns-access · 5 | POST P/uma-policy/{resource ID} creates a named client policy with scope names. GET collection filters by resource, name, scope and pagination. Preserve clients and description for reports. PUT /{policy ID} replaces scopes. DELETE /{policy ID} revokes. |
| A1 | OrgGroupService, KeycloakClientService · 6, 7, 10 | GET A/resource?name= and A/scope expose IDs and names. GET A/policy/search?name= finds exact names or returns 204. POST A/policy/group and PUT A/policy/group/{id} create or update group references. GET A/policy/{type}/{id} returns the policy. |
| A2 | KeycloakClientPolicyService · 6, 7, 8 | POST A/permission/scope and PUT or DELETE A/permission/scope/{id} manage positive unanimous permissions with one linked group policy, scope IDs and zero or one resource. Empty resources means all resources declaring the scope. List A/permission by name and A/policy by resource. GET A/policy/{id}/scopes, /resources and /associatedPolicies resolve associations for reports and updates. Return associated scopes in ascending name order for Portal v2 and v3 organization roles. |

## Portal regression requirements

* **A3** Before creating role permissions on an existing organization, add missing organization scopes, including System.Manage. Preserve existing scopes and grants. Leave runtime and subsystem resources unchanged. Exercise this through the v3 organization access update and the Portal legacy scope tests.
* **I5** On first Keycloak login, persist the provided email on both the Portal user and the temporary identity. When editing the current user's permissions, refresh the session with the forwarded token ID, falling back to its current token ID. Editing another user must leave the current session unchanged. See the Portal first-login and UMA session refresh tests.
* **I6** When saving a product environment, distinguish an omitted credential issuer from an explicit clear. Only query PostgreSQL for an actual issuer ID. See the Portal clear-credential-issuer tests.

## Gateway integration and login

* **T4** The Gateway Admin API (`clients/uma/kcprotect.py`) uses the same resourceAuthServer URL for protection tokens and decisions. Accept its configured client_credentials form on T only for the configured confidential client. Obtain the token from Keycloak and preserve its issuer. Require a valid bearer subject, audience and a single resource ID or name with scope for response_mode=decision. Return a true result on permit and 403 on denial. The Portal and gateway must share the same Cedar tenant. See scenario 11.
* **I4** The optional [browser check](../../tests/login.spec.js) must enter through the Portal’s provider login button, follow the redirect to the configured Keycloak origin, complete authentication, display My Access and verify the issuer and username on the Portal session token.
* **M1–M5** See the [migration requirements](../../tools/README.md) for ID preservation, supported policies, validation, backups and rollback.

## Operational requirements

* **O1** Use Go, embedded Cedar and PostgreSQL. Authorize only a matching subject, client or group on a registered requested resource and action. Deny unmatched requests. Preserve unrelated permissions across concurrent mutations. Test with Go isolation checks and scenarios 3–6.
* **O2** Persist changes across restarts, bootstrap once, and consume tickets atomically. Verify by restarting after registration, fetching the original ID, then checking an expired ticket. Expose database readiness at GET /healthz. Build a non-root container with a runnable Dockerfile.
* **O3** Use Playwright API tests against the Portal's disposable realm, including its actual adapters. Use JSON arrays for empty lists, 201 for creation, 204 for successful updates/deletes and JSON errors for invalid requests. Keep implementation in src, specs here and dependency decisions in docs/adrs.

The supported subset excludes Keycloak's generic policy editor, arbitrary policy types, user-managed external resource servers, OAuth issuance, and automatic migration of live Keycloak stores. The local seed covers APS scope permissions and omits the unrelated default wildcard permission. The Portal Cypress suite covers the wider UI and gateway workflows.
