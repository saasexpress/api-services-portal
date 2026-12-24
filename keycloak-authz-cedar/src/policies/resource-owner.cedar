permit(principal is User, action, resource is Resource)
when { principal == resource.owner };
