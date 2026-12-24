// Both claims must come from the same introspected Keycloak token.
permit(principal is User, action == Action::"manage", resource is ResourceServer)
when {
    principal == resource.serviceAccount &&
    context.client == resource.client
};
