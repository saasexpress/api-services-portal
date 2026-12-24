jest.mock('../../services/maintenance', () => ({}));
jest.mock('../../services/uma2', () => ({}));
jest.mock('../../services/keycloak', () => ({}));
jest.mock('../../services/keystone', () => ({}));
jest.mock('../../services/workflow', () => ({}));

const { Oauth2ProxyAuthStrategy } = require('../../auth/auth-oauth2-proxy');

test('first Keycloak login saves the same email on the user and session', async () => {
  const executeGraphQL = jest.fn()
    .mockResolvedValueOnce({ data: { createUser: { id: '1' } } })
    .mockResolvedValueOnce({});
  const strategy = Object.create(Oauth2ProxyAuthStrategy.prototype);
  const find = jest.fn()
    .mockResolvedValueOnce([])
    .mockResolvedValueOnce([])
    .mockResolvedValueOnce([{}]);
  strategy.keystone = {
    getListByKey: () => ({ adapter: { find } }),
    createContext: jest.fn(),
    executeGraphQL,
  };
  strategy._authenticateItem = jest.fn();
  const email = 'new@example.org';
  await strategy.register_user({
    oauth_user: {
      preferred_username: 'new@idir',
      provider_username: 'new',
      identity_provider: 'idir',
      jti: 'session',
      email,
    },
  });
  expect(executeGraphQL.mock.calls.map(([call]) => call.variables.email))
    .toEqual([email, email]);
});
