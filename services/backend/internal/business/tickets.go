package business

import (
	"context"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

type TicketChange struct {
	ResourceID, Email, Name, PolicyID string
	Clients                           []string
	Scopes                            []string
}

func (g Gateways) Team(ctx context.Context, u data.Identity, subject, resource, operation string, change TicketChange, ids []string) (any, error) {
	if u.Namespace == nil || resource == "" || !slices.Contains(u.Roles, "api-owner") {
		return nil, Forbidden
	}
	k := g.KC
	perms, err := k.Access(ctx, subject, resource)
	if err != nil {
		return nil, err
	}
	if len(perms) != 1 || perms[0].ID != resource || !slices.Contains(perms[0].Scopes, "Namespace.Manage") {
		return nil, Forbidden
	}
	pat, err := k.Login(ctx)
	if err != nil {
		return nil, err
	}
	r, err := k.Resource(ctx, pat, resource)
	if err != nil {
		return nil, err
	}
	if r.Name != *u.Namespace || r.Type != "namespace" {
		return nil, Forbidden
	}
	if operation == "createUmaPolicy" || operation == "updateUmaPolicy" || operation == "deleteUmaPolicy" {
		if r.ID != resource {
			return nil, Forbidden
		}
		return g.clientPolicy(ctx, pat, r, operation, change)
	}
	if operation == "getResourceSet" {
		return map[string]any{"id": resource, "name": r.Name, "type": r.Type, "resource_scopes": r.Scopes}, nil
	}
	if operation == "getUmaPoliciesForResource" || operation == "getOrgPoliciesForResource" {
		return k.Policies(ctx, pat, resource, operation == "getOrgPoliciesForResource")
	}
	tickets, err := k.Tickets(ctx, pat, resource)
	if err != nil {
		return nil, err
	}
	switch operation {
	case "getPermissionTicketsForResource":
		matched := slices.Clone(tickets)
		err = k.Enrich(ctx, pat, tickets)
		if err == nil {
			err = g.Store.TicketNames(ctx, matched)
			for i, t := range matched {
				if t.RequesterEmail != "" {
					tickets[i].RequesterName = t.RequesterName
					tickets[i].RequesterEmail = t.RequesterEmail
				}
			}
		}
		return tickets, err
	case "revokePermissions":
		for _, id := range ids {
			if !slices.ContainsFunc(tickets, func(t data.Ticket) bool { return t.ID == id }) {
				return nil, Forbidden
			}
		}
		for _, id := range ids {
			if err = k.RemoveTicket(ctx, pat, id); err != nil {
				return nil, err
			}
		}
		return true, nil
	case "grantPermissions", "updatePermissions":
	default:
		return nil, Unsupported
	}
	email := strings.TrimSpace(change.Email)
	if email == "" || change.Scopes == nil {
		return nil, Forbidden
	}
	allowed := map[string]bool{}
	for _, scope := range r.Scopes {
		allowed[scope.Name] = true
	}
	for _, scope := range change.Scopes {
		if !allowed[scope] {
			return nil, Forbidden
		}
	}
	user, err := k.FindIDIR(ctx, pat, email)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, ticket := range tickets {
		if ticket.Requester != user {
			continue
		}
		if operation == "grantPermissions" {
			return nil, Occupied
		}
		have[ticket.ScopeName] = true
		if !slices.Contains(change.Scopes, ticket.ScopeName) {
			if err = k.RemoveTicket(ctx, pat, ticket.ID); err != nil {
				return nil, err
			}
		}
	}
	added := []data.Ref{}
	for _, scope := range change.Scopes {
		if have[scope] {
			continue
		}
		ticket, err := k.AddTicket(ctx, pat, resource, user, scope)
		if err != nil {
			return nil, err
		}
		added = append(added, ticket)
		have[scope] = true
	}
	return added, nil
}

// Changes must be bound to a client-only policy returned for this resource.
// Never use a caller-supplied policy ID as the target without checking ownership.
func (g Gateways) clientPolicy(ctx context.Context, pat string, r data.Resource, op string, c TicketChange) (any, error) {
	existing, err := g.KC.Policies(ctx, pat, r.ID, false)
	if err != nil {
		return nil, err
	}
	if op != "deleteUmaPolicy" {
		if !consumerName.MatchString(c.Name) || len(c.Scopes) == 0 || len(c.Clients) > 0 && !slices.Equal(c.Clients, []string{c.Name}) {
			return nil, Forbidden
		}
		for _, scope := range c.Scopes {
			allowed := false
			for _, s := range r.Scopes {
				if s.Name == scope {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, Forbidden
			}
		}
	}
	for _, p := range existing {
		if op == "deleteUmaPolicy" && c.PolicyID != p.ID || op != "deleteUmaPolicy" && p.Name != c.Name {
			continue
		}
		if p.ID == "" || len(p.Users)+len(p.Groups) > 0 || !slices.Equal(p.Clients, []string{p.Name}) {
			return nil, Forbidden
		}
		switch op {
		case "deleteUmaPolicy":
			return true, g.KC.DeleteClientPolicy(ctx, pat, p.ID)
		case "createUmaPolicy":
			return nil, Occupied
		case "updateUmaPolicy":
			return g.KC.SaveClientPolicy(ctx, pat, r.ID, p.ID, c.Name, c.Scopes)
		}
	}
	if op != "createUmaPolicy" {
		return nil, Forbidden
	}
	return g.KC.SaveClientPolicy(ctx, pat, r.ID, "", c.Name, c.Scopes)
}
