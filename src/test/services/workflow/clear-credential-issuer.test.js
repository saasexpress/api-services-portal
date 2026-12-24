import { ValidateActiveEnvironment } from '../../../services/workflow/validate-active-environment';
import { lookupCredentialIssuerById } from '../../../services/keystone';

jest.mock('../../../services/keystone', () => ({
  lookupCredentialIssuerById: jest.fn(),
  lookupProductEnvironmentServices: async () => ({
    product: { namespace: 'gateway', dataset: { organization: { name: 'org' } } },
    services: [],
    flow: 'kong-api-key-only',
  }),
}));
jest.mock('../../../services/workflow', () => ({
  getGwaProductEnvironment: async () => ({ issuerEnvConfig: {} }),
}));
jest.mock('../../../services/org-groups', () => ({
  NamespaceService: class {
    async login() {}
    async getNamespaceOrganizationDetails() {
      return { name: 'org', enabled: true };
    }
  },
}));

test('clearing the issuer for API key access skips the issuer lookup', async () => {
  const error = jest.fn();
  await ValidateActiveEnvironment(
    {}, 'update', { id: '1', active: true }, {}, { credentialIssuer: null }, error
  );
  expect(error).not.toHaveBeenCalled();
  expect(lookupCredentialIssuerById).not.toHaveBeenCalled();
});
