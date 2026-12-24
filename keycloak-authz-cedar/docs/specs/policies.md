# Cedar authorization decisions

## D1 · One policy set per decision

Each [policy file](../../src/policies/) contains one Cedar statement. Its filename without the extension is its diagnostic ID. The engine parses the embedded files at startup and fails startup on a parse error. Changes require rebuilding and redeploying the service. Grant changes take effect on the next evaluation without a rebuild.

For each requested resource and registered action, evaluate the entire policy set once. Return the action once if Cedar permits it. A matching forbid overrides every permit. No matching permit means denial. The service also denies the decision if any rule reports an evaluation error, even if another rule matches. It logs the failing policy ID without token data. Diagnostic reasons stay internal to preserve Keycloak response formats.

## D2 · Policy inventory

| Policy ID | Required condition |
| --- | --- |
| [resource-owner](../../src/policies/resource-owner.cedar) | The authenticated user ID equals the resource owner ID. |
| [direct-grant](../../src/policies/direct-grant.cedar) | A single ticket on this resource contains the requester, scope ID, action name and granted flag set to true. A pending ticket contributes no permit. |
| [uma-user](../../src/policies/uma-user.cedar) | A UMA policy on the resource names the user and action together. |
| [uma-client](../../src/policies/uma-client.cedar) | A UMA policy on the resource names the authenticated OAuth client and action together. |
| [scope-group](../../src/policies/scope-group.cedar) | The user belongs to a Keycloak group linked to this scope on the resource or across the tenant. |
| [scope-user](../../src/policies/scope-user.cedar) | The user matches a linked user policy for the local or tenant-wide scope. |
| [scope-client](../../src/policies/scope-client.cedar) | The OAuth client matches a linked client policy for the local or tenant-wide scope. |
| [registered-scope](../../src/policies/registered-scope.cedar) | Forbid use of any scope ID and action name pair absent from the resource, including for its owner. |
| [manage-authorization](../../src/policies/manage-authorization.cedar) | For the management action on a ResourceServer, require both the configured service account subject and the configured client ID. |

## D3 · Trusted inputs and isolation

[Go](../../src/facts.go) loads a tenant snapshot, indexes grants and joins a scope permission to its single referenced group, user or client policy. The result is a set of facts independent of who is asking. No stored value is evaluated as Cedar source.

* The principal is a User. Its parents are the current Keycloak Group IDs. The authenticated OAuth Client comes from introspection. User, Group and Client IDs occupy separate Cedar types, even when their text is identical.
* Each Resource stores its owner, registered scope pairs, ticket records and UMA subject/action pairs. The Action uses the Portal scope name. The Scope uses the persistent ID.
* For the requested scope ID, `context.local` holds subjects linked to this resource. `context.global` holds subjects linked through permissions with an empty resource list. Missing links contribute no subjects. Never combine one grant's subject with another grant's action.
* Management uses a distinct ResourceServer entity. A regular resource named like the server or a scope named `manage` cannot grant access to management APIs.

The service keeps authentication, request selection, data validation, storage and Keycloak wire formats in Go. The Cedar forbid enforces scope registration. The migration tool still rejects unsupported negative Keycloak policies and multi-policy combinations.

## D4 · Verification

Run `go test ./...` from the service directory. [Go tests](../../src/decision_test.go) assert decision reasons, forbid precedence, failed evaluation, independent grants, cross-resource isolation, identity types, both management claims and membership changes. [Playwright](../../tests/portal.spec.js) exercises ownership, pending and overlapping grants, revocation, organization permissions and the Gateway Admin API against live services. See the [run instructions](../../README.md#run-locally).
