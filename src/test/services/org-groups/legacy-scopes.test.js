import { OrgAuthzService } from '../../../services/org-groups/authz';
import { UMAResourceRegistrationService } from '../../../services/uma2';

jest.mock('../../../services/keycloak', () => ({}));
jest.mock('../../../services/uma2', () => ({
  UMAResourceRegistrationService: jest.fn(),
}));

test.each(['organization', 'runtime', 'subsystem'])(
  'reconciles organization scopes only on existing organization resources (%s)',
  async (type) => {
    const resource = { id: 'existing', resource_scopes: [{ name: 'Dataset.Manage' }] };
    const ensureResourceScopes = jest.fn().mockResolvedValue(resource);
    UMAResourceRegistrationService.mockImplementation(() => ({
      findResourceByName: async () => resource,
      ensureResourceScopes,
    }));
    const service = new OrgAuthzService({});
    expect(await service.createIfMissingResource(type, 'unit')).toEqual({
      id: resource.id,
      created: false,
    });
    if (type === 'organization') {
      expect(ensureResourceScopes).toHaveBeenCalledWith(resource, [
        'GroupAccess.Manage',
        'Namespace.Assign',
        'Dataset.Manage',
        'System.Manage',
      ]);
    } else {
      expect(ensureResourceScopes).not.toHaveBeenCalled();
    }
  }
);
