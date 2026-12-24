# Portal regression against Cedar · 2026-12-24

The initial pre-Compose Portal Cypress run covered 137 specs and 1,091 cases. The initial result was 1,079 passes, five failures and seven pending. A focused rerun of the four affected specs and their setup passed 41 of 41. Counting each case once using its latest result gives **1,084 passed, seven pending, zero unresolved failures**. The entire suite was run once. The table shows the original failures alongside the pass count after retesting.

| Cypress group | Specs | Initial failures | Passed after retests | Pending |
| --- | ---: | ---: | ---: | ---: |
| 01-api-key | 11 | 0 | 76 | 1 |
| 02-client-credential-flow | 14 | 0 | 74 | 0 |
| 03-manage-labels | 5 | 0 | 23 | 0 |
| 04-gateway-services | 2 | 0 | 14 | 0 |
| 05-migrate-user | 1 | 0 | 9 | 0 |
| 06-refresh-credential | 2 | 0 | 11 | 0 |
| 07-manage-control | 3 | 0 | 63 | 0 |
| 08-client-role | 5 | 0 | 42 | 0 |
| 09-update-product-env | 9 | 0 | 90 | 0 |
| 10-clear-resources | 6 | 0 | 38 | 0 |
| 11-activity-feed | 2 | 0 | 19 | 0 |
| 12-access-permission | 10 | 0 | 49 | 0 |
| 13-namespace-preview-mode | 2 | 0 | 12 | 0 |
| 14-org-assignment | 5 | 0 | 63 | 0 |
| 15-aps-api | 8 | 1 | 117 | 0 |
| 16-gwa-cli | 4 | 0 | 31 | 1 |
| 17-delete-application | 4 | 0 | 26 | 0 |
| 18-scan-astra-result | 1 | 0 | 1 | 0 |
| 19-api-v3 | 7 | 2 | 41 | 0 |
| 20-gateways | 2 | 0 | 25 | 0 |
| 21-sdx-api | 18 | 2 | 89 | 0 |
| 22-kong3-regression | 1 | 0 | 3 | 0 |
| 23-notifications | 2 | 0 | 14 | 0 |
| 24-self-issuing-credentials | 7 | 0 | 59 | 0 |
| 25-common-sso | 6 | 0 | 95 | 5 |

## Findings and verification

* The v2 and v3 organization role responses exposed scopes in registration order. Cedar now sorts associated scopes by name. The v3 update also needed the Portal to register missing scopes on an existing organization before writing permissions.
* The SDX Consumers page required the host feeder to use the SDX Kong admin port 8002. Compose uses the container port 8001 on its separate host. The onboarding spec required the disposable realm's local bootstrap account. The local fixture was supplied with client management rights.
* Portal logs revealed a null issuer lookup, a user ID written into the session token ID field, and a missing email on first registration. A separate rerun of the five client credential team access cases passed without the duplicate session error. Added backend regression tests. All 429 Portal backend tests passed, as did the TypeScript build.
* All 12 Playwright checks passed, including a Chrome login through Keycloak and OAuth2 Proxy. Verified the authenticated session's issuer and username. Go tests and vet passed for the service and migration tool.

## Environment and limits

Ran the Portal's ordered Cypress configuration in headless Electron on Linux ARM64 with the optional Astra scanner disabled. The seven pending cases were two existing GWA status checks and five Common SSO matrix entries marked N/A. No Cypress assertions were changed.

The local stack used Podman and host Node processes, Keycloak 26.5.3, OAuth2 Proxy 7.8.1 and PostgreSQL 17. The Portal and Gateway Admin API used the same Cedar service. The local run used a disposable realm and separate authorization database. This run did not test a production cutover.

### Focused rerun

From the Portal e2e directory with the same test stack and fixtures available, run

```sh
npx cypress run --headless --browser electron --config-file cypress.config.ts \
  --env TransferProtocol=http,ASTRA_SCAN_ENABLED=false \
  --spec 'cypress/tests/15-aps-api/01-create-api.cy.ts,cypress/tests/15-aps-api/02-organization.cy.ts,cypress/tests/19-api-v3/02-organization.ts,cypress/tests/21-sdx-api/v1/09-e2e-tests.ts,cypress/tests/21-sdx-api/v1/12-css-onboarding-hold.ts'
```
