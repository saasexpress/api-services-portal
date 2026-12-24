// Only current Keycloak memberships are parents of the requesting user.
permit(principal is User, action, resource is Resource)
when { principal in context.local.groups || principal in context.global.groups };
