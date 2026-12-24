# 003 · Integration tests and local fixtures

Accepted. Verify the HTTP contract and exercise the same adapters the Portal imports.

| Direct test dependency | Decision and cost |
| --- | --- |
| @playwright/test | Use APIRequestContext against live services for repeatable wire-level checks and assertions. The optional login check also uses an installed Chrome browser. |
| @keycloak/keycloak-admin-client 26.0.6 | Match the Portal's locked admin SDK to detect path, token provider and response incompatibilities. Adds an ESM dependency requiring modern Node. |
| keycloak-connect 26.1.1 | Exercise the Portal's actual enforcer request encoding. This deprecated adapter is confined to the compatibility test. Revisit when the Portal replaces it. |
| node-fetch 2.7.0 | Satisfy the existing Portal TypeScript services' CommonJS fetch import. Node's built-in fetch cannot resolve that package import. |
| winston 3.17.0 | Load the existing Portal logger without mocking it. Keep test verbosity low to avoid printing request details. |

The test script supplies these packages via NODE_PATH so that testing the Portal adapters does not require installing the full application. The lockfile records resolved versions, integrity and the complete transitive tree. Transitive dependencies are accepted only through their parent package and must be reviewed with lockfile changes. None ship in the service image.

Python 3's standard json module extracts a development fixture from the Portal realm. No Python packages, Python runtime in the image, or Keycloak database access are needed. The fixture is intentionally tied to the realm IDs.

The optional login test uses Playwright's Chromium driver with an installed Chrome binary. It follows the real OAuth2 Proxy redirect and checks the returned Portal session. See the [migration tool decision](../../tools/README.md#dependency-decision) for why the CLI reuses pgx and the standard library.
