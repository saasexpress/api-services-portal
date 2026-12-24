const { test, expect } = require('@playwright/test');
const { randomUUID } = require('node:crypto');
const realm = require('../../local/keycloak/master-realm.json');
const client = realm.clients.find((c) => c.clientId === 'gwa-api');
const account = realm.clients.find((c) => c.clientId === 'aps-portal');
const janis = realm.users.find((u) => u.username === 'janis@idir');
const benny = realm.users.find((u) => u.username === 'benny@idir');
const issuer = process.env.OIDC_ISSUER || 'http://keycloak.localtest.me:9081/auth/realms/master';
const base = process.env.AUTHZ_BASE_URL || 'http://127.0.0.1:9082';
const tokenPath = '/protocol/openid-connect/token';
const endpoint = base + '/realms/master' + tokenPath;
const protection = base + '/realms/master/authz/protection/';
const admin = base + '/admin/realms/master/clients/' + client.id + '/authz/resource-server/';
const resources = protection + 'resource_set';
const grants = protection + 'permission/ticket';
const policies = protection + 'uma-policy';
const grant_type = 'urn:ietf:params:oauth:grant-type:uma-ticket';
const bearer = (token) => ({ Authorization: 'Bearer ' + token });
const basic = {
  Authorization: 'Basic ' + Buffer.from(client.clientId + ':' + client.secret).toString('base64'),
};
const view = 'Namespace.View',
  manage = 'Namespace.Manage',
  sdx = 'Subsystem.Manage';

let service, user, member, machine, api;
async function json(response, status = 200) {
  expect(response.status(), await response.text()).toBe(status);
  if (status !== 204) return response.json();
}
test.beforeAll(async ({ playwright }) => {
  api = await playwright.request.newContext();
  async function login(form) {
    return (await json(await api.post(issuer + tokenPath, { form }))).access_token;
  }
  const session = (c) =>
    login({ grant_type: 'client_credentials', client_id: c.clientId, client_secret: c.secret });
  const loginUser = (username, password) =>
    login({ grant_type: 'password', client_id: 'admin-cli', scope: 'openid', username, password });
  service = await session(client);
  machine = await session(account);
  user = await loginUser(janis.username, 'awsummer');
  member = await loginUser(benny.username, 'benny');
});
test.afterAll(async () => api?.dispose());
async function call(
  method,
  url,
  data,
  status = method === 'POST' ? 201 : method === 'GET' ? 200 : 204,
) {
  return json(await api.fetch(url, { method, data, headers: bearer(service) }), status);
}
const get = (url) => call('GET', url);
const post = (url, data) => call('POST', url, data);
const put = (url, data) => call('PUT', url, data);
const del = (url) => call('DELETE', url);
const name = () => 'pw-' + randomUUID();
const resource = (extra = {}) =>
  post(resources, {
    name: name(),
    type: 'namespace',
    ownerManagedAccess: true,
    resource_scopes: [view, manage],
    ...extra,
  });
const grant = (v, scopeName, granted = true, requester = janis.id) =>
  post(grants, { resource: v._id, requester, granted, scopeName });
const ticket = async (scopes, resource_id) =>
  (await post(protection + 'permission', [{ resource_id, resource_scopes: scopes }])).ticket;
const redeem = (ticket, token = user) =>
  api.post(endpoint, {
    headers: bearer(token),
    form: { grant_type, ticket, submit_request: 'false', response_mode: 'permissions' },
  });
const enforce = (permission, token = user, mode = 'permissions') =>
  api.post(endpoint, {
    headers: basic,
    form: {
      grant_type,
      audience: client.clientId,
      subject_token: token,
      permission,
      response_mode: mode,
    },
  });

test('login stays on Keycloak and access to management is restricted', async () => {
  await json(await api.get(resources), 401);
  await json(await api.get(resources, { headers: bearer('invalid') }), 401);
  await json(await api.get(resources, { headers: bearer(user) }), 403);
  await json(await api.get(admin + 'scope', { headers: bearer(machine) }), 403);
  await json(await api.post(endpoint, { form: { grant_type: 'password' } }), 400);
  await json(
    await api.post(endpoint, { form: { grant_type, permission: 'platform', subject_token: user } }),
    401,
  );
  expect(await get(resources + '?name=platform&exactName=true')).toHaveLength(1);
});

test('register, search, rename, add SDX scopes and remove a gateway', async () => {
  const uri = '/' + name();
  const v = await resource({ uris: [uri] });
  const url = resources + '/' + v._id;
  expect(v.resource_scopes.map((s) => s.name)).toEqual([view, manage]);
  expect(await get(resources + '?uri=' + encodeURIComponent(uri))).toEqual([v._id]);
  expect(
    await get(
      resources +
        '?name=' +
        v.name +
        '&type=namespace&owner=' +
        client.id +
        '&scope=' +
        view +
        '&first=0&max=1000',
    ),
  ).toEqual([v._id]);
  expect(await get(resources + '?name=' + v.name + '&first=1')).toEqual([]);
  await call('POST', resources, { name: v.name, type: v.type }, 409);
  await put(url, {
    _id: v._id,
    name: v.name,
    type: v.type,
    owner: v.owner,
    displayName: 'New display',
    uris: [uri],
    scopes: [view, manage, sdx],
    ownerManagedAccess: true,
  });
  expect((await get(url)).displayName).toBe('New display');
  await grant(v, sdx);
  expect(await json(await enforce(v.name + '#' + sdx))).toMatchObject([
    { rsid: v._id, scopes: [sdx] },
  ]);
  await del(url);
  await call('GET', url, undefined, 404);
  expect(await get(grants + '?resourceId=' + v._id)).toEqual([]);
});

test('pending request, named approval, migration, update and revocation', async () => {
  const v = await resource();
  const g = await grant(v, view, false);
  await json(await redeem(await ticket([view], v._id)), 403);
  const query = '?resourceId=' + v._id + '&requester=' + janis.id + '&scopeId=' + g.scope;
  expect(await get(grants + query + '&returnNames=true&granted=false')).toMatchObject([
    { requesterName: janis.username, resourceName: v.name, scopeName: view },
  ]);
  await put(grants, { ...(await get(grants + '/' + g.id)), granted: true });
  expect(await get(grants + query + '&granted=true')).toHaveLength(1);
  await call('POST', grants, g, 409);
  await grant(v, view, true, benny.id);
  expect(
    (await get(grants + '?requester=' + benny.id)).some(
      (p) => p.resource === v._id && p.scope === g.scope,
    ),
  ).toBeTruthy();
  await put(grants, {
    id: g.id,
    resource: v._id,
    requester: janis.id,
    scopeName: view,
    granted: false,
  });
  await json(await enforce(v.name + '#' + view), 403);
  await del(grants + '/' + g.id);
  expect(await get(grants + query)).toEqual([]);
  await del(resources + '/' + v._id);
});

test('scope discovery, concurrent grants, replay denial, REST checks and namespace switch RPT', async () => {
  const v = await resource({ resource_scopes: [view, manage, sdx, 'Connection.Manage'] });
  await Promise.all([view, sdx].map((s) => grant(v, s)));
  const t = await ticket([manage, sdx]);
  const perms = await json(await redeem(t));
  expect(perms.find((p) => p.rsid === v._id)).toEqual({
    rsid: v._id,
    rsname: v.name,
    scopes: [sdx],
  });
  await json(await redeem(t), 400);
  await json(await enforce(v.name + '#Connection.Manage'), 403);
  await json(await enforce(v.name + '#' + view, member), 403);
  const rpt = await json(await enforce(v.name, user, ''));
  const claims = JSON.parse(Buffer.from(rpt.access_token.split('.')[1], 'base64url'));
  expect(claims.authorization.permissions).toEqual([
    { rsid: v._id, rsname: v.name, scopes: [view, sdx] },
  ]);
  await del(resources + '/' + v._id);
});

test('service account policy report, scope replacement, client cleanup and denial', async () => {
  const v = await resource();
  const p = await post(policies + '/' + v._id, {
    name: account.clientId,
    clients: [account.clientId],
    scopes: [manage],
  });
  expect(await get(policies + '?resource=' + v._id)).toEqual([p]);
  expect(
    (await get(policies + '?name=' + account.clientId)).some((row) => row.id === p.id),
  ).toBeTruthy();
  await json(await enforce(v.name + '#' + manage, machine));
  await put(policies + '/' + p.id, { ...p, scopes: [view] });
  await json(await enforce(v.name + '#' + manage, machine), 403);
  await json(await enforce(v.name + '#' + view, machine));
  await del(policies + '/' + p.id);
  await json(await enforce(v.name + '#' + view, machine), 403);
  await del(resources + '/' + v._id);
});

test('organization group policy, linked permission, associations and membership decisions', async () => {
  const v = await resource({
    name: 'org/' + name(),
    type: 'organization',
    resource_scopes: ['Dataset.Manage', 'GroupAccess.Manage'],
  });
  const [row] = await get(admin + 'resource?name=' + v.name);
  const [a, b] = row.scopes;
  expect((await get(admin + 'scope')).some((s) => s.id === a.id)).toBeTruthy();
  const common = { logic: 'POSITIVE', decisionStrategy: 'UNANIMOUS' };
  const group = realm.groups
    .find((g) => g.path === '/organization-admin')
    .subGroups.find((g) => g.path === '/organization-admin/ca.bc.gov');
  const input = {
    ...common,
    name: name(),
    type: 'group',
    groups: [{ id: group.id, extendChildren: false }],
  };
  await call('GET', admin + 'policy/search?name=' + input.name, undefined, 204);
  const p = await post(admin + 'policy/group', input);
  await put(admin + 'policy/group/' + p.id, { ...input, description: 'Updated' });
  expect((await get(admin + 'policy/search?name=' + input.name)).description).toBe('Updated');
  expect((await get(admin + 'policy/group/' + p.id)).groups[0].id).toBe(group.id);
  const data = {
    ...common,
    name: name(),
    type: 'scope',
    resources: [row._id],
    scopes: [a.id],
    policies: [p.id],
  };
  const perm = await post(admin + 'permission/scope', data);
  const path = admin + 'policy/' + perm.id + '/';
  expect(await get(admin + 'permission?name=' + data.name)).toEqual([perm]);
  expect(await get(admin + 'policy?resource=' + row._id)).toEqual([perm]);
  expect(await get(path + 'resources')).toMatchObject([{ _id: v._id }]);
  expect(await get(path + 'scopes')).toEqual([a]);
  expect(await get(path + 'associatedPolicies')).toMatchObject([{ id: p.id }]);
  await json(await enforce(v.name + '#' + a.name, member));
  await json(await enforce(v.name + '#' + b.name, member), 403);
  await put(admin + 'permission/scope/' + perm.id, { ...data, scopes: [b.id, a.id] });
  expect((await get(path + 'scopes')).map((s) => s.name)).toEqual(['Dataset.Manage', 'GroupAccess.Manage']);
  await put(admin + 'permission/scope/' + perm.id, { ...data, scopes: [b.id] });
  await json(await enforce(v.name + '#' + a.name, member), 403);
  await json(await enforce(v.name + '#' + b.name, member));
  await del(admin + 'permission/scope/' + perm.id);
  await del(admin + 'policy/group/' + p.id);
  await json(await enforce(v.name + '#' + b.name, member), 403);
  await del(resources + '/' + v._id);
});

test('Portal TypeScript adapters use Keycloak sessions and Cedar for UMA, admin and the REST enforcer', async () => {
  const {
    getUma2FromIssuer,
  } = require('../../src/services/keycloak/keycloak-api');
  const {
    KeycloakTokenService,
  } = require('../../src/services/keycloak/token-service');
  const {
    KeycloakPermissionTicketService,
  } = require('../../src/services/keycloak/permission-ticket-service');
  const {
    KeycloakClientPolicyService,
  } = require('../../src/services/keycloak/client-policy-service');
  const {
    UMAResourceRegistrationService,
    UMAPermissionService,
    UMA2TokenService,
  } = require('../../src/services/uma2');
  const Keycloak = require('keycloak-connect');
  Object.assign(process.env, {
    OIDC_ISSUER: issuer,
    AUTHZ_BASE_URL: base,
    GWA_RES_SVR_CLIENT_ID: client.clientId,
  });
  const uma = await getUma2FromIssuer(issuer, client.clientId);
  expect(uma.token_endpoint).toBe(issuer + tokenPath);
  expect(uma.uma_token_endpoint).toBe(endpoint);
  const other = await getUma2FromIssuer(issuer, 'cypress-auth-profile');
  expect(other.resource_registration_endpoint).toBe(issuer + '/authz/protection/resource_set');
  const pat = await new KeycloakTokenService(uma.token_endpoint).getKeycloakSession(
    client.clientId,
    client.secret,
  );
  const registry = new UMAResourceRegistrationService(uma.resource_registration_endpoint, pat);
  const gateway = await registry.createResourceSet({
    name: name(),
    type: 'namespace',
    resource_scopes: [manage],
    ownerManagedAccess: true,
  });
  try {
    await registry.updateDisplayName(gateway.name, 'Portal test');
    await registry.ensureResourceScopes(await registry.findResourceByName(gateway.name), [sdx]);
    const service = new KeycloakPermissionTicketService(issuer, pat);
    const grant = await service.createOrUpdatePermission(gateway.id, janis.id, false, sdx);
    const permissions = new UMAPermissionService(uma.permission_endpoint, pat);
    const tokens = new UMA2TokenService(uma.uma_token_endpoint);
    const list = async () =>
      tokens.getPermittedResourcesUsingTicket(
        user,
        await permissions.requestTicket([{ resource_id: gateway.id, resource_scopes: [sdx] }]),
      );
    expect(await list()).toEqual([]);
    await service.approvePermission(gateway.id, janis.id, grant.scope);
    expect(await list()).toMatchObject([{ rsid: gateway.id, scopes: [sdx] }]);
    const adapter = new Keycloak(
      {},
      {
        serverUrl: base,
        realm: 'master',
        clientId: client.clientId,
        secret: client.secret,
        bearerOnly: true,
        public: false,
      },
    );
    const req = { headers: { authorization: 'Bearer ' + user } };
    await new Promise((resolve, reject) =>
      adapter.enforcer([gateway.name + ':' + sdx])(
        req,
        { status: (s) => reject(Error('Enforcer rejected ' + s)), end() {} },
        (err) => (err ? reject(err) : resolve()),
      ),
    );
    expect(req.permissions[0].scopes).toEqual([sdx]);
    const adminApi = await new KeycloakClientPolicyService(issuer).login(
      client.clientId,
      client.secret,
    );
    const matches = await adminApi.findPermissionsMatchingPolicy(
      client.id,
      'organization-admin',
      'group-organization-admin-ca.bc.gov-policy',
    );
    expect(matches.some((p) => p.config.resources[0].name === 'org/ca.bc.gov')).toBeTruthy();
  } finally {
    await registry.deleteResourceSet(gateway.id);
  }
});

test('organization, subsystem and runtime registration and initial realm permissions', async () => {
  for (const [type, prefix] of [
    ['subsystem', 'sys'],
    ['runtime', 'rg'],
  ]) {
    const v = await resource({ name: prefix + '/' + name(), type, resource_scopes: [] });
    expect(
      await get(resources + '?name=' + encodeURIComponent(v.name) + '&exactName=true'),
    ).toEqual([v._id]);
    expect((await get(resources + '/' + v._id)).resource_scopes).toEqual([]);
    await del(resources + '/' + v._id);
  }
  const org = await resource({
    name: 'org/' + name(),
    type: 'organization',
    resource_scopes: ['System.Manage'],
  });
  try {
    await json(await enforce(org.name + '#System.Manage', user));
    await json(await enforce(org.name + '#System.Manage', member), 403);
    const found = await json(await redeem(await ticket(['System.Manage'])));
    expect(found.some((r) => r.rsid === org._id)).toBeTruthy();
  } finally {
    await del(resources + '/' + org._id);
  }
});

test('removing and re-adding a scope does not revive old privileges', async () => {
  const v = await resource();
  const url = resources + '/' + v._id;
  try {
    await grant(v, view);
    await post(policies + '/' + v._id, {
      name: name(),
      clients: [account.clientId],
      scopes: [view],
    });
    const update = (scopes) =>
      put(url, { _id: v._id, name: v.name, type: v.type, scopes, ownerManagedAccess: true });
    await update([manage]);
    await update([manage, view]);
    await json(await enforce(v.name + '#' + view), 403);
    await json(await enforce(v.name + '#' + view, machine), 403);
    await call(
      'POST',
      grants,
      { resource: v._id, requester: janis.id, granted: true, scopeName: sdx },
      400,
    );
  } finally {
    await del(url);
  }
});

test('Portal admin SDK creates and updates a group policy and legacy discovery remains available', async () => {
  const {
    getUma2FromIssuer,
  } = require('../../src/services/keycloak/keycloak-api');
  const {
    KeycloakClientPolicyService,
  } = require('../../src/services/keycloak/client-policy-service');
  const AdminClient = require('@keycloak/keycloak-admin-client').default;
  Object.assign(process.env, {
    OIDC_ISSUER: issuer,
    AUTHZ_BASE_URL: base,
    GWA_RES_SVR_CLIENT_ID: client.clientId,
  });
  const kc = new AdminClient({ baseUrl: issuer.split('/realms/')[0], realmName: 'master' });
  kc.setAccessToken(service);
  const sdk = new KeycloakClientPolicyService(null).useAdminClient(kc);
  const input = {
    type: 'group',
    logic: 'POSITIVE',
    decisionStrategy: 'UNANIMOUS',
    name: name(),
    groups: [{ id: realm.groups[0].id, extendChildren: false }],
  };
  const policy = await sdk.createOrUpdatePolicy(client.id, input);
  try {
    const updated = await sdk.createOrUpdatePolicy(client.id, { ...input, description: 'Revised' });
    expect(updated.id).toBe(policy.id);
    expect(updated.description).toBe('Revised');
    expect((await kc.clients.find({ clientId: client.clientId }))[0].id).toBe(client.id);
    delete process.env.AUTHZ_BASE_URL;
    expect((await getUma2FromIssuer(issuer)).token_endpoint).toBe(issuer + tokenPath);
  } finally {
    process.env.AUTHZ_BASE_URL = base;
    await del(admin + 'policy/group/' + policy.id);
  }
});

test('Gateway Admin API obtains a Keycloak protection token and enforces Cedar decisions', async () => {
  const form = { grant_type: 'client_credentials', client_id: client.clientId, client_secret: client.secret };
  await json(await api.post(endpoint, { form: { ...form, client_secret: 'wrong' } }), 401);
  const pat = (await json(await api.post(endpoint, { form }))).access_token;
  expect(JSON.parse(Buffer.from(pat.split('.')[1], 'base64url')).iss).toBe(issuer);
  const v = await resource();
  try {
    const ids = await json(await api.get(resources, {
      params: { name: v.name, exactName: true },
      headers: bearer(pat),
    }));
    expect(ids).toEqual([v._id]);
    const decision = (token) => api.post(endpoint, {
      headers: bearer(token),
      form: { grant_type, audience: client.clientId, permission: ids[0] + '#' + manage,
        submit_request: 'False', response_mode: 'decision' },
    });
    await json(await decision(user), 403);
    const g = await grant(v, manage);
    expect(await json(await decision(user))).toEqual({ result: true });
    await json(await decision(member), 403);
    await del(grants + '/' + g.id);
    await json(await decision(user), 403);
  } finally {
    await del(resources + '/' + v._id);
  }
});

test('a resource owner receives only registered scopes and cannot manage the server', async () => {
  const v = await resource({ owner: { id: janis.id }, resource_scopes: [view] });
  try {
    await json(await enforce(v.name + '#' + view));
    await json(await enforce(v.name + '#' + manage), 403);
    await json(await enforce(v.name + '#' + view, member), 403);
    await json(await api.get(resources + '/' + v._id, { headers: bearer(user) }), 403);
  } finally {
    await del(resources + '/' + v._id);
  }
});

test('overlapping direct and UMA user grants survive independent revocation', async () => {
  const v = await resource();
  try {
    const direct = await grant(v, view, false);
    const uma = await post(policies + '/' + v._id, {
      name: name(),
      users: [janis.id],
      scopes: [view],
    });
    const checkView = () => enforce(v.name + '#' + view);
    await json(await checkView());
    await json(await enforce(v.name + '#' + manage), 403);
    await json(await enforce(v.name + '#' + view, member), 403);
    await put(grants, { ...direct, granted: true });
    expect(await json(await redeem(await ticket([view, manage], v._id)))).toEqual([
      { rsid: v._id, rsname: v.name, scopes: [view] },
    ]);
    await del(policies + '/' + uma.id);
    await json(await checkView());
    await del(grants + '/' + direct.id);
    await json(await checkView(), 403);
  } finally {
    await del(resources + '/' + v._id);
  }
});
