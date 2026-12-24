// A pending ticket neither grants access nor cancels an independent permit.
permit(principal is User, action, resource is Resource)
when {
    resource.tickets.contains({
        requester: principal, scope: context.scope, operation: action, granted: true
    })
};
