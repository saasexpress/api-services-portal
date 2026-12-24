// Applies to every permit, including ownership and tenant-wide scope permissions.
forbid(principal, action, resource is Resource)
unless { resource.scopes.contains({id: context.scope, operation: action}) };
