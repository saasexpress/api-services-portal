import { switchTo } from '../../../services/keystone';
import { updatePermissions } from '../../../services/workflow/ns-uma-perm-access';

jest.mock('../../../authz/enforcement', () => ({ EnforcementPoint: jest.fn() }));
jest.mock('../../../services/keycloak', () => ({}));
jest.mock('../../../services/workflow', () => ({}));
jest.mock('../../../services/keystone', () => ({ switchTo: jest.fn() }));
jest.mock('../../../services/workflow/ns-uma-perm-access', () => ({
  updatePermissions: jest.fn(),
}));
jest.mock('../../../lists/extensions/Common', () => ({
  getEnvironmentContext: async () => ({}),
}));

const { extensions } = require('../../../lists/extensions/UMAPermissionTicket');

test.each([
  ['self', undefined, 'current'],
  ['self', 'refreshed', 'refreshed'],
  ['another', 'refreshed', null],
])('editing %s permissions with token %s preserves session identity', async (userId, jti, expected) => {
  switchTo.mockClear();
  updatePermissions.mockResolvedValue({ userId, result: [] });
  const extendGraphQLSchema = jest.fn();
  extensions[0]({ extendGraphQLSchema });
  const { mutations } = extendGraphQLSchema.mock.calls[0][0];
  const mutation = mutations.find((m) => m.schema.startsWith('updatePermissions('));
  const context = {
    authedItem: { namespace: 'gateway' },
    req: {
      headers: { 'x-forwarded-access-token': 'token' },
      user: { sub: 'self', jti: 'current', provider: 'idir' },
      oauth_user: { jti },
    },
  };
  await mutation.resolver(null, { data: { scopes: [] } }, context, null, {});
  if (expected) {
    expect(switchTo).toHaveBeenCalledWith(context, 'gateway', 'token', 'current', expected, 'idir');
  } else {
    expect(switchTo).not.toHaveBeenCalled();
  }
});
