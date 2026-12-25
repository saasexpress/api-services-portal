# Portal compatibility status

The local Compose stack runs the API in Go. This is a partial port of the dev branch. Do not cut over a production installation yet.

## HTTP

The [REST inventory](rest.md) lists all 133 operations. Each has a Go handler. Routing alone does not establish behavioral parity.

| Surface | Implemented behavior | Limitations |
| --- | --- | --- |
| Session | Keycloak sign-in and sign-out, session lookup, gateway selection and clearing | Requires OAuth2 Proxy and a valid forwarded Portal access token. Existing Keystone sessions require a new sign-in. |
| Public discovery | Directory list and detail and identifier generation in v1, v2 and v3, documentation in v1 and v2, roles and organization lookups in v2 and v3, route availability in v3 | Based on the local data model. Error formats and filtering have not been compared for every input. |
| Gateway management | v2 namespaces and v3 gateways list, create and delete, plus organization writes, draft datasets, assignment, removal, gateway lists and activity | Deletion checks remaining grants, pending requests and shared providers. Forced removal can clean up the gateway’s own service accounts. Role summaries use the Portal role definitions. Membership replacement supports preconfigured Keycloak organization groups and IDIR recipients. |
| Publication | v2 and v3 gateway directory preview, product export, dataset and product writes, Kong service discovery and the GWA proxy | Draft dataset writes and inactive product creation. The upstream gateway API still runs separately. |
| Authorization | Managed issuer create, list, update and delete in v2 and v3, shared provider creation, and the earlier issuer write route | Registration is limited to the configured Keycloak issuer. Shared provider changes require access to the owning gateway. |
| Gateway records | v2 and v3 profile, activity, draft dataset reads and inactive item deletion, v3 links and service route summaries (plugin configuration omitted) | No forced removal of dependent access. Some activity events and attachment content are unavailable. |
| Operations | Health, about, API discovery response, private feeder, task updates and provisioning callbacks | Content publishing requires a slug. No public legacy feed API. The private feed supports only the entities implemented in the data package. |
| SDX | Subsystems, catalogs, OpenAPI specifications, gateway roles, connections, lifecycle dispatch, activity and onboarding notifications | R1 creation requires an integration bound to the requesting subsystem. Proposed configuration changes and updates to approved R1 resources are incomplete. |
| Reports | Gateway and consumer exports, workbook generation | Detailed role and ACL columns still need comparison with legacy exports. |

## GraphQL

POST /gql/api accepts the exact documents packaged from services/authz/graphql-whitelist. The 201 files contain 191 distinct documents. Go dispatches 190 distinct documents, including two invalid documents that return GraphQL errors. The remaining introspection query is unavailable. These counts describe dispatch only.

| Workflow | Document suffixes |
| --- | --- |
| Invalid historical selections and undefined mutation variable, rejected before execution | ea167e eab65c |
| Namespace update without assignment arguments | 093a62 |
| Earlier review details, approvals, issuers and activation | d90843 f1a699 1cfabf 5561d1 c9e3c7 681d06 |
| JWT configuration, consumer roles, ACL membership and individual controls | b680e8 3f49e7 8d4dec 7073cc e373a8 e5f972 |
| BCeID business profiles | 64bc12 f5a769 4dbd7b cb3a6c 3a56c3 1f3608 |
| Earlier consumer lists, service controls, activity and profile updates | 2fd4f6 93b84d ead187 600990 ffe211 adb2e7 6109bf 02a1cb b2c257 f201b4 |
| Earlier personal access, form, consumer and request selections | 11eb04 19e539 ff7109 647e6a b458fc e416ed 26f198 fabe95 418bde 4f8965 e22f2c 6e5241 5d889f c6990f c80a0c d3af35 e4615f e5e2fa a46069 6fc494 b1f8bc 680ee1 7fb1c5 e3eb85 ed7ebd a28296 |
| Legacy product, environment, control and review operations | b3627d 5742c2 ca2753 858cc0 270ce3 40235f |
| Authorization profiles and product creation | 16c14e 351991 999380 274a66 958751 835d9a a7c98d f8e05c 03e7f2 e0d6fa a7198b 7d372d e5cd89 19eaf3 b40df8 |
| Client scope management | 1f4e73 b7df46 4f77cd |
| Consumer labels | 1e1a46 21b871 |
| Consumer linking, revocation and rejection | b33498 59b528 6cad1c |
| Credential rotation and request cancellation | c3bf09 72b5db da4627 e81b92 |
| Gateway activity | ab160b fda0c9 efc736 25d785 413411 |
| Catalog creation and removal | c9e0e6 d43e71 51da16 8cdc18 ad3862 ae9430 e89d3a |
| Gateway service lists, details and metrics | 447aac 6bbb90 58458d 423efa f190c0 009886 50721a 7f474b 91cd73 |
| Organization, legal and dataset lookups | 1e1ba6, eb765e, baaf73, 1af923, 45c0fc, a7ee78, fbb712 |
| Gateway selection, changes and gateway deletion | 0dc9ad, 5918f7, 85071c, d7f179, c826ea, a5ae8c, 42a853, afc05a, 51c470, b2df18, b739d9, 9d5e16, 5f8043, 339568, d81cec, 922bd9 |
| Team tickets, resource and policy reads | 710ac3, d78565, 7e4a9a, 33a029, eeebd7, 990f9d, 1fc5e5, f7b2ea, 215818, 9b5070, 947d84, cb7391, 62d8d7, 411eb0, a27509, ca2482, a53363, 9befd7, ccede3, a0fe3f, cc221e, 95d8d5 |
| Service account list and creation | 627fb1, f43758, 61a4f5 |
| Products, services and environments | 021c11, 8214eb, 54b531, 55bb3d, 232878, 418f05, b9f31a, 5e0b44, 95add9, 9db2f5, db328d, 23a92e, 014de0 |
| Applications and request form | 62194b, 70d2f3, a7b31f, b3ac61, 312522, 8b0644, 7fc130, f0c654 |
| Access request submission, personal access and key collection | e1b6fe, 0c2f56, 86e872, a4320a |
| Manager review, consumer list and approval | e02805, 32ae3f, 4a7c34, 92a948, 0c6fa7, 02ce40, d0c67b, 498abc, 427398 |
| Consumer details and secondary ACL grants | 17d5dc, 386f4b, 6fb067, 5deac5 |

Application edits accept a name and description together. Deletion requires an unused application. Catalog removal checks for access requests and grants. Gateway services and routes come from Kong. Historical metrics require populated PostgreSQL records.

## Credentials and approvals

Each request belongs to the signed-in application owner. Legal acceptance and submission share a transaction. Credential collection locks the request, creates a Kong consumer and returns the secret or generated private key once. The service stores a reference and public material. Managed issuer registration credentials remain in the existing private PostgreSQL field. The API masks those credentials in profile responses.

* Managed client credentials support secrets, generated RSA keys, supplied public keys and configured JWKS origins. A manual request creates a disabled confidential client. Approval applies authorized default scopes and service-account role mappings before enabling it. A shared profile uses the parent for registration and a separate audience per environment.
* ACL-backed API keys receive the environment ACL at approval. The key-only flow uses a pending request-termination plugin until approval. Automatic collection activates access directly. Managers can maintain labels, IP restrictions and local or Redis rate limits for bound routes and services.
* Rotation currently covers Kong keys and managed client secrets. Cancellation and removal are constrained by ownership, namespace, active grants and related records. Linked consumers, shared clients and SDX resources need additional lifecycle handling.

PostgreSQL, Keycloak and Kong do not share a transaction. The backend attempts to reverse new registrations, grants, scope mappings and plugin changes on failure. Interrupted operations, failed deletions and credential rotations can require manual reconciliation. Review these paths before production use.

## Remaining work

Unported operations return HTTP 501 and unknown query text returns 403. No operation falls back to Keystone. Introspection is unavailable. Remaining gaps include advanced provisioning, reconciliation after upstream failures, some user migration cases, historical activity, validation errors and some combinations of access controls. BCeID lookup requires configured credentials and has only been tested locally with sample XML.

## Verification on the local stack

On 2026-12-24 the complete unmodified Cypress suite ran on a freshly seeded, isolated Compose project against one Go image (213b9de29ff1). The Electron runner exited successfully. The 137 per-spec results total 1,091 checks, with 1,084 passing, zero failing, seven pending and zero skipped. This run used HTTP transport with optional Astra scanning disabled. See the [local command](../README.md#check-compatibility).

Two pending GWA status tests require a Kubernetes API. Five Common SSO matrix cases are explicitly marked inapplicable by the suite. Keycloak login, logout, CLI credential validation, JWT and secret rotation, gateway deletion, SDX provisioning and notification flows ran against the local services.

The HTTP inventory tests verify dispatch. PostgreSQL tests exercise ownership, repeated submission, legal acceptance, one-time collection, masking on update, gateway isolation, labels, rotation, activity, revocation and rollback.
