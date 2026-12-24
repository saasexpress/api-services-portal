permit(principal is User, action, resource is Resource)
when { resource.uma.contains({subject: context.client, operation: action}) };
