# 6. Use Go standard library cryptography and Keycloak registration APIs

Accepted. The Portal must issue confidential clients, support a developer-supplied public key, and expose generated private keys only at collection time.

Use crypto/rand for secrets, crypto/rsa for 4096-bit key generation, crypto/x509 for SPKI and PKCS#8 encoding, and encoding/pem for the existing UI format. Use the existing HTTP client and the configured issuer for registration, client administration, scope changes and role changes. A second Keycloak SDK would duplicate the existing transport and token handling. The Go module gains no extra dependencies.

Reject untrusted issuer destinations. Scope changes use Keycloak's default-client-scopes subresource and preserve unrelated realm scopes. Only profiles that explicitly list a role can grant it. Use net/netip for Kong IP allow lists. Redis rate limits are enforced by Kong, so the Portal needs no Redis client.

The original PostgreSQL schema stores issuer connection secrets. Restrict database and backup access accordingly. A future secret-store integration would require a migration and an additional decision.
