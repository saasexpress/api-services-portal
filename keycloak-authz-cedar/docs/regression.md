# Portal regression against Cedar · 2026-12-24

## Named Cedar policy refactor

After rebuilding the Cedar image and starting the Compose stack, all 14 Playwright checks passed. These included Chrome login through Keycloak, resource owner isolation, and revocation with both direct and UMA user grants. All 39 Cypress cases in the four focused specs below passed with zero pending or skipped. The optional Astra scanner was disabled.

| Cypress spec | Passed |
| --- | ---: |
| 02-client-credential-flow/01-client-cred-team-access.cy.ts | 5 |
| 15-aps-api/01-create-api.cy.ts | 4 |
| 15-aps-api/02-organization.cy.ts | 21 |
| 19-api-v3/02-organization.ts | 9 |

Go tests and vet passed for the service and migration tool. The [decision tests](../src/decision_test.go) check diagnostic IDs, forbid precedence, cross-scope isolation and management authorization. See the [policy inventory](specs/policies.md).

## Full suite before the policy refactor

**All 137 specs passed in one complete Compose run** at commit `766bda3f`. Cypress 13.17.0 reported 1,084 passed, zero failed, seven pending and zero skipped across 1,091 cases. The runner exited with status 0. Reported test duration was 1 hour, 2 minutes and 32 seconds.

The pending cases were the two GWA status checks gated on Kubernetes API access and five Common SSO scope combinations marked N/A. No Cypress assertions were changed.

| Cypress group | Specs | Passed | Failed | Pending |
| --- | ---: | ---: | ---: | ---: |
| 01-api-key | 11 | 76 | 0 | 1 |
| 02-client-credential-flow | 14 | 74 | 0 | 0 |
| 03-manage-labels | 5 | 23 | 0 | 0 |
| 04-gateway-services | 2 | 14 | 0 | 0 |
| 05-migrate-user | 1 | 9 | 0 | 0 |
| 06-refresh-credential | 2 | 11 | 0 | 0 |
| 07-manage-control | 3 | 63 | 0 | 0 |
| 08-client-role | 5 | 42 | 0 | 0 |
| 09-update-product-env | 9 | 90 | 0 | 0 |
| 10-clear-resources | 6 | 38 | 0 | 0 |
| 11-activity-feed | 2 | 19 | 0 | 0 |
| 12-access-permission | 10 | 49 | 0 | 0 |
| 13-namespace-preview-mode | 2 | 12 | 0 | 0 |
| 14-org-assignment | 5 | 63 | 0 | 0 |
| 15-aps-api | 8 | 117 | 0 | 0 |
| 16-gwa-cli | 4 | 31 | 0 | 1 |
| 17-delete-application | 4 | 26 | 0 | 0 |
| 18-scan-astra-result | 1 | 1 | 0 | 0 |
| 19-api-v3 | 7 | 41 | 0 | 0 |
| 20-gateways | 2 | 25 | 0 | 0 |
| 21-sdx-api | 18 | 89 | 0 | 0 |
| 22-kong3-regression | 1 | 3 | 0 | 0 |
| 23-notifications | 2 | 14 | 0 | 0 |
| 24-self-issuing-credentials | 7 | 59 | 0 | 0 |
| 25-common-sso | 6 | 95 | 0 | 5 |

## Findings and verification

* The v2 and v3 organization role responses exposed scopes in registration order. Cedar now sorts associated scopes by name. The v3 update also needed the Portal to register missing scopes on an existing organization before writing permissions.
* The Compose feeder reached the SDX control plane on its internal port 8001. Keycloak imported the disposable realm and created the bootstrap user automatically. The Consumers page and Common SSO onboarding specs both passed.
* Portal logs revealed a null issuer lookup, a user ID written into the session token ID field, and a missing email on first registration. A separate rerun of the five client credential team access cases passed without the duplicate session error. Added backend regression tests. All 429 Portal backend tests passed, as did the TypeScript build.
* All 12 Playwright checks passed, including a Chrome login through Keycloak and OAuth2 Proxy. Verified the authenticated session's issuer and username. Go tests and vet passed for the service and migration tool.

## Environment and limits

Docker Compose v2.39.4 ran the services on Podman 5.7.0 through the Docker-compatible socket on Linux ARM64. Podman Compose built the images with an empty file for the optional npm token. The Portal and Gateway Admin API sent authorization requests to Cedar. PostgreSQL 17 stored authorization state separately from the Portal and Keycloak databases on PostgreSQL 14. Keycloak 26.5.3 and OAuth2 Proxy 7.8.1 handled login.

The Cypress container ran Electron against all default services with the optional Astra scanner disabled. This run used local fixtures and did not exercise a production migration. See the [Portal setup](../../README.md#local-deployment) and [migration runbook](../tools/README.md).
