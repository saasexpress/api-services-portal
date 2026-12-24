import KeycloakAdminClient from '@keycloak/keycloak-admin-client';

// Only the Portal resource server moves. Other credential issuers retain
// their own UMA endpoints, even if they share the same Keycloak host.
export function authzIssuer(issuer: string, clientId = process.env.GWA_RES_SVR_CLIENT_ID) {
  const base = process.env.AUTHZ_BASE_URL?.replace(/\/$/, '');
  if (
    !base ||
    issuer !== process.env.OIDC_ISSUER ||
    clientId !== process.env.GWA_RES_SVR_CLIENT_ID
  ) {
    return issuer;
  }
  return base + issuer.slice(issuer.lastIndexOf('/realms/'));
}

export function authzAdmin(client: KeycloakAdminClient) {
  const issuer = client.baseUrl + '/realms/' + client.realmName;
  const target = authzIssuer(issuer);
  if (target === issuer) return client;

  // Never mutate the shared user/group admin client or log in through Cedar.
  const authz = new KeycloakAdminClient({
    baseUrl: target.slice(0, target.lastIndexOf('/realms/')),
    realmName: client.realmName,
  });
  authz.registerTokenProvider(client);
  return authz;
}
