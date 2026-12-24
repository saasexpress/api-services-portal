permit(principal is User, action, resource is Resource)
when {
    context.local.clients.contains(context.client) ||
    context.global.clients.contains(context.client)
};
