permit(principal is User, action, resource is Resource)
when { context.local.users.contains(principal) || context.global.users.contains(principal) };
