# API Services Portal on Kubernetes

## Run the complete local stack

Use a Linux or macOS development machine with Bash, Python 3, Git, Helm 3, kubectl, [kind](https://kind.sigs.k8s.io/docs/user/quick-start/) and Docker or [rootless Podman](https://kind.sigs.k8s.io/docs/user/rootless/). The tested cluster used kind 0.30.0, Kubernetes 1.34.0 and Helm 3.19.0 on ARM64. Allow space for the build caches and a second copy of the images inside kind.

From the repository root run

```sh
# For Podman only
export KIND_EXPERIMENTAL_PROVIDER=podman

deploy/kind/up.sh
deploy/kind/forward.sh
```

Leave the second command running. Open [the Portal](http://localhost:14180). For login, map `aps-keycloak` to `127.0.0.1` on the browser machine. For example, start a separate Chromium profile without changing system DNS.

```sh
chromium --user-data-dir="$(mktemp -d)" \
  --host-resolver-rules="MAP aps-keycloak 127.0.0.1" http://localhost:14180
```

Choose API Providers and IDIR. Sign in with the local test account in [the Portal setup guide](../../README.md#local-deployment). The browser and the pods must use the same Keycloak issuer, `http://aps-keycloak:19081/auth/realms/master`. The test realm contains local accounts with known passwords. Keep the cluster isolated and the forwards bound to loopback.

The script creates or reuses the single-node `aps-chart` cluster, release `aps` and namespace `aps`. It uses a separate kubeconfig at `~/.kube/aps-chart`. Set `APS_KUBECONFIG` or `APS_NAMESPACE` consistently across scripts to override these. It builds the Portal images from the checkout, uses the pinned Cedar source from the image workflow when needed, and reuses the Compose Kong and Gateway Admin API images when available. It builds missing gateway images from the local Dockerfile and a pinned bcgov/gwa-api checkout. The Cedar seed comes from the same b43ba952 revision as the fallback engine.

The sandbox loads the Compose fixtures into a fresh persistent database. It generates fresh application, session and database credentials in Kubernetes Secrets. Re-running the script preserves the existing credentials, volume and seed marker. The script waits for readiness, runs both Helm tests and verifies a Keycloak service token against the Cedar protection API. The CLI images run with `--help` only. To retest a chart-only change with the existing node images, set `APS_REUSE_LOADED_IMAGES=1`. Restart port forwarding after a rollout.

```sh
export KUBECONFIG="$HOME/.kube/aps-chart"
kubectl -n aps get pods,svc,pvc
helm test aps -n aps
kubectl -n aps exec -i deploy/aps-portal -c gateway-api -- python3 - <deploy/kind/verify.py
```

To remove the entire disposable cluster, including its database, run `kind delete cluster --name aps-chart` with the same provider and kubeconfig. Helm uninstall alone retains the PostgreSQL volume.

## Traffic and storage

| Component | Responsibility |
| --- | --- |
| OAuth2 Proxy | The Portal Service exposes only port 4180. It forwards access and ID tokens to the Go API on loopback. Redis stores sessions. |
| Go backend | Verifies tokens against Keycloak, handles REST and GraphQL, and proxies the UI to the internal frontend Service. |
| Frontend | [BC Gov generic-api](https://github.com/bcgov/helm-charts/tree/main/charts/generic-api) 2.0.1 manages the Vite/Nginx Deployment and Service. |
| Cedar | Handles UMA and resource server APIs. Keycloak handles sign-in, service credentials, users, groups and client registration. |
| PostgreSQL | A StatefulSet initializes separate databases and roles on first startup. The SQL is packaged from the same schema used by Compose. Changes to initialization files do not migrate an existing volume. |
| Sandbox gateway | Kong, the Gateway Admin API and feeder share the Portal pod for local testing. The Kong admin API, private Go listener and feeder bind to loopback. Kong migrations run before startup. |

The sandbox covers the Portal application and its gateway stack. SDX hybrid control planes, partner provisioning, external mail, scanners and Cypress mocks are separate integrations. Configure their endpoints and credentials through `backend.extraEnv` and `backend.extraEnvSecret` where applicable. The chart does not install those external systems.

## Install in a shared cluster

Use an existing Keycloak realm and a provisioned gateway. Use a backend image built from a revision containing `AUTHZ_ISSUER` support. Pin all images to the intended release or commit. Configure pull credentials in both `imagePullSecrets` and `frontend.imagePullSecrets` for private GHCR packages. Build the locked dependency before installing from source.

```sh
helm repo add bcgov https://bcgov.github.io/helm-charts
helm dependency build charts/portal
helm lint charts/portal -f my-values.yaml
helm upgrade --install aps charts/portal -n portal --create-namespace \
  -f my-values.yaml --wait --timeout 8m
helm test aps -n portal
```

Example overrides for externally managed dependencies

```yaml
portalUrl: https://portal.example.org
credentialsSecret: portal-credentials
keycloak:
  enabled: false
  issuer: https://login.example.org/realms/portal
  realm: portal
  clientId: aps-portal
  cliClientId: gwa-cli # Set to "" to disable CLI user tokens.
cedar:
  clientId: gwa-api
  clientUUID: replace-with-resource-server-id
  serviceAccountSub: replace-with-service-account-id
postgres:
  enabled: false
gateway:
  apiUrl: http://gateway-api:2000
  kongAdminUrl: http://kong-admin:8001
ingress:
  enabled: true
  className: nginx
  tlsSecret: portal-tls
```

Register the exact OAuth redirect URL `https://portal.example.org/oauth2/callback` and logout URL `https://portal.example.org/signout`. Set the provider and developer login choices with `backend.providerIds` and `backend.developerIds`. The Gateway Admin API must use the same Cedar service for resource authorization. Limit database, administrator and authorization access with the cluster's network policies.

Create the credentials Secret before installing. Its default name is `<release>-credentials`. Use a secret manager and supply these keys.

| Key | Value |
| --- | --- |
| `portal-dsn`, `cedar-dsn` | Separate PostgreSQL connection strings. Preload the Portal schema when using an external database. Cedar creates its tables on startup. |
| `resource-secret`, `client-secret` | Keycloak resource server and Portal OAuth client secrets, respectively |
| `cookie-secret`, `redis-password`, `rpt-key` | A 32-character random OAuth cookie secret, a Redis password and at least 32 random bytes for Cedar signing |
| `postgres-password`, `portal-password`, `cedar-password` | Only for bundled PostgreSQL. Match the DSNs to the roles keystonejsuser and cedar, databases keystonejs and cedar, and host `<release>-postgres`. |
| `keycloak-jdbc-url`, `keycloak-password` | Only for bundled Keycloak. Its realm import Secret defaults to `<release>-realm`. |

Use the [database migration CLI](../../services/backend/README.md) for an existing Portal and the [Cedar migration CLI](https://github.com/saasexpress/api-services-portal/blob/b43ba9529fffe010f2db4348de377003877b99d3/keycloak-authz-cedar/tools/README.md) for authorization state. No migration runs automatically. For a fresh Cedar tenant, an optional `cedar.seedSecret` supplies `seed.json` on first startup. Without a seed or import, a new tenant has no grants. Restart affected workloads after rotating credentials.

## Full Cypress regression on kind

On Linux with rootless Podman, run `KIND_EXPERIMENTAL_PROVIDER=podman deploy/kind/up.sh` first to build and load the local images. Use the repository's local Compose fixtures on the `aps-net` network, including Mailpit, the OAS validator, JWKS, Common SSO, STEP and upstream mocks, SDX control and edge, provisioner and SDX UI. Use fresh test fixtures. The suite mutates shared mock and SDX data, so avoid concurrent runs. The host kubectl binary must run in Alpine and match the host architecture.

Provide a local Cypress image built from `e2e/Dockerfile` with the matching GWA CLI and provisioner harness. Run from the repository root with the image name set as needed.

```sh
APS_CYPRESS_IMAGE=localhost/aps-cypress-e2e python3 deploy/kind/cypress.py
```

The runner installs a separate release in a fresh namespace on `kind-aps-chart`. The runner and its dedicated provisioner and SDX UI clients share loopback forwards to the release. Host aliases route the fixed Keycloak issuer back to the in-cluster service. The Portal, OAuth proxy, Keycloak, Cedar, PostgreSQL, Redis, Kong, Gateway Admin API and feeder all run in kind. External fixtures remain in Podman. The sandbox proxy returns the session access token required by the GWA CLI. Only this regression profile uses the test realm and Redis fixture credentials. Keep it isolated.

Cypress runs the full configured spec list from a disposable copy of Git HEAD with Electron over HTTP. The optional Astra scanner is disabled. Reports and screenshots remain in the printed results directory. The runner propagates failures and removes its temporary namespace and containers on exit. Rebuild the local images after application changes.
