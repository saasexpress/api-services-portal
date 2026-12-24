// Bind the requested action and resource to a single grant. A pending
// permission ticket never authorizes its requester.
permit(principal, action, resource)
when {
    context.granted &&
    (context.resources.isEmpty() || context.resources.contains(resource)) &&
    context.actions.contains(action) &&
    (context.users.contains(principal) ||
     context.clients.contains(context.client) ||
     context.groups.containsAny(context.memberships))
};
