package data

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"sort"
	"strings"
)

type GroupMember struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
}
type Membership struct {
	Member GroupMember `json:"member"`
	Roles  []string    `json:"roles"`
}
type OrganizationAccess struct {
	Name    string            `json:"name"`
	Parent  string            `json:"parent"`
	Members []Membership      `json:"members"`
	Groups  map[string]string `json:"-"`
}
type groupBranch struct {
	ID, Name, Path string
	SubGroups      []groupBranch
}

func (k Keycloak) OrganizationAccess(ctx context.Context, pat, name string) (OrganizationAccess, error) {
	return k.roleMembership(ctx, pat, name, "ca.bc.gov", []string{"organization-admin", "system-admin"})
}
func (k Keycloak) SubsystemAccess(ctx context.Context, pat, name string) (OrganizationAccess, error) {
	return k.roleMembership(ctx, pat, name, "systems", []string{"subsystem-owner", "tech-lead", "access-manager"})
}
func (k Keycloak) roleMembership(ctx context.Context, pat, name, root string, roles []string) (OrganizationAccess, error) {
	out := OrganizationAccess{Name: name, Groups: map[string]string{}, Members: []Membership{}}
	var roots []groupBranch
	err := call(ctx, "GET", k.admin()+"/groups?search="+url.QueryEscape(name)+"&exact=true&briefRepresentation=false&max=1000", pat, nil, &roots)
	if err != nil {
		return out, err
	}
	if len(roots) >= 1000 {
		return out, ErrFlow
	}
	for len(roots) > 0 {
		g := roots[0]
		roots = append(roots[1:], g.SubGroups...)
		if g.Name != name || g.ID == "" {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(g.Path, "/"), "/")
		if len(parts) < 3 || parts[1] != root || parts[len(parts)-1] != name || !slices.Contains(roles, parts[0]) {
			continue
		}
		parent := "/" + strings.Join(parts[1:len(parts)-1], "/")
		if out.Parent != "" && out.Parent != parent || out.Groups[parts[0]] != "" {
			return out, ErrRequest
		}
		out.Parent = parent
		out.Groups[parts[0]] = g.ID
	}
	if len(out.Groups) == 0 {
		return out, ErrRequest
	}
	index := map[string]int{}
	for _, role := range roles {
		id := out.Groups[role]
		if id == "" {
			continue
		}
		var users []KeycloakUser
		if err := call(ctx, "GET", k.admin()+"/groups/"+url.PathEscape(id)+"/members?briefRepresentation=false&max=1000", pat, nil, &users); err != nil {
			return out, err
		}
		if len(users) >= 1000 {
			return out, ErrFlow
		}
		for _, u := range users {
			if u.ID == "" {
				return out, ErrRequest
			}
			i, found := index[u.ID]
			if !found {
				i = len(out.Members)
				index[u.ID] = i
				display := strings.TrimSpace(u.FirstName + " " + u.LastName)
				if names := u.Attributes["display_name"]; len(names) > 0 && names[0] != "" {
					display = names[0]
				}
				if display == "" {
					display = u.Username
				}
				out.Members = append(out.Members, Membership{Member: GroupMember{u.ID, u.Username, u.Email, display}})
			}
			out.Members[i].Roles = append(out.Members[i].Roles, role)
		}
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].Member.Username < out.Members[j].Member.Username })
	return out, nil
}

// Resolve and validate every recipient before changing any memberships.
func (k Keycloak) SyncMembers(ctx context.Context, pat string, current, desired OrganizationAccess) error {
	if current.Parent != desired.Parent || current.Name != desired.Name || desired.Members == nil {
		return ErrRequest
	}
	type binding struct{ user, group string }
	wanted, have := map[binding]bool{}, map[binding]bool{}
	seen := map[string]bool{}
	for _, m := range desired.Members {
		if m.Member.Email == "" || len(m.Roles) == 0 {
			return ErrRequest
		}
		id, err := k.FindIDIR(ctx, pat, m.Member.Email)
		if err != nil {
			return err
		}
		if seen[id] {
			return ErrRequest
		}
		seen[id] = true
		for _, role := range m.Roles {
			if current.Groups[role] == "" {
				return ErrRequest
			}
			wanted[binding{id, current.Groups[role]}] = true
		}
	}
	for _, m := range current.Members {
		for _, role := range m.Roles {
			have[binding{m.Member.ID, current.Groups[role]}] = true
		}
	}
	var undo []func() error
	for _, step := range []struct {
		from, to        map[binding]bool
		method, reverse string
	}{{wanted, have, "PUT", "DELETE"}, {have, wanted, "DELETE", "PUT"}} {
		for b := range step.from {
			if step.to[b] {
				continue
			}
			endpoint := k.admin() + "/users/" + url.PathEscape(b.user) + "/groups/" + url.PathEscape(b.group)
			if err := call(ctx, step.method, endpoint, pat, nil, nil); err != nil {
				for i := len(undo) - 1; i >= 0; i-- {
					err = errors.Join(err, undo[i]())
				}
				return err
			}
			undo = append(undo, func() error { return call(context.WithoutCancel(ctx), step.reverse, endpoint, pat, nil, nil) })
		}
	}
	return nil
}
