package data

import (
	"context"
	"errors"
	"net/url"
	"slices"
)

type Policy struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	Description      *string  `json:"description"`
	Logic            string   `json:"logic"`
	DecisionStrategy string   `json:"decisionStrategy"`
	Owner            string   `json:"owner"`
	Clients          []string `json:"clients"`
	Users            []string `json:"users"`
	Groups           []string `json:"groups"`
	Scopes           []string `json:"scopes"`
}

func (k Keycloak) Policies(ctx context.Context, pat, resource string, org bool) ([]Policy, error) {
	result := []Policy{}
	filter := "?resource=" + url.QueryEscape(resource)
	if !org {
		err := call(ctx, "GET", k.authorizationIssuer()+"/authz/protection/uma-policy"+filter, pat, nil, &result)
		return result, err
	}
	var clients []struct{ ID, ClientID string }
	if err := call(ctx, "GET", k.admin()+"/clients?clientId="+url.QueryEscape(k.Client), pat, nil, &clients); err != nil {
		return nil, err
	}
	if len(clients) != 1 || clients[0].ClientID != k.Client {
		return nil, errors.New("unknown resource server")
	}
	base := k.authorizationAdmin() + "/clients/" + clients[0].ID + "/authz/resource-server/policy"
	var permissions []struct{ ID, DecisionStrategy string }
	if err := call(ctx, "GET", base+filter, pat, nil, &permissions); err != nil {
		return nil, err
	}
	for _, permission := range permissions {
		path := base + "/" + url.PathEscape(permission.ID)
		var resources []Resource
		var scopes, associated []struct{ ID, Type, Name string }
		for _, part := range []struct {
			name   string
			target any
		}{{"resources", &resources}, {"scopes", &scopes}, {"associatedPolicies", &associated}} {
			if err := call(ctx, "GET", path+"/"+part.name, pat, nil, part.target); err != nil {
				return nil, err
			}
		}
		if len(resources) != 1 || resources[0].ID != resource {
			return nil, errors.New("unexpected permission resource")
		}
		for _, ref := range associated {
			if ref.Type != "group" {
				continue
			}
			var group struct {
				ID, Name, Type, Logic string
				Description           *string
				Groups                []struct{ ID string }
			}
			if err := call(ctx, "GET", base+"/group/"+url.PathEscape(ref.ID), pat, nil, &group); err != nil {
				return nil, err
			}
			p := Policy{ID: group.ID, Name: group.Name, Type: group.Type, Logic: group.Logic, Description: group.Description, DecisionStrategy: permission.DecisionStrategy, Owner: clients[0].ID, Groups: []string{}, Users: []string{}, Scopes: []string{}}
			for _, s := range scopes {
				p.Scopes = append(p.Scopes, s.Name)
			}
			seen := map[string]bool{}
			for _, g := range group.Groups {
				endpoint := k.admin() + "/groups/" + url.PathEscape(g.ID)
				var detail struct{ Path string }
				if err := call(ctx, "GET", endpoint, pat, nil, &detail); err != nil {
					return nil, err
				}
				p.Groups = append(p.Groups, detail.Path)
				var members []struct{ ID, Email string }
				if err := call(ctx, "GET", endpoint+"/members?max=1000", pat, nil, &members); err != nil {
					return nil, err
				}
				for _, m := range members {
					if !seen[m.ID] {
						seen[m.ID] = true
						p.Users = append(p.Users, m.Email)
					}
				}
			}
			slices.Sort(p.Groups)
			result = append(result, p)
		}
	}
	return result, nil
}

func (k Keycloak) SaveClientPolicy(ctx context.Context, pat, resource, id, name string, scopes []string) (Ref, error) {
	endpoint := k.authorizationIssuer() + "/authz/protection/uma-policy/"
	payload := map[string]any{"name": name, "description": "Service Acct " + name, "clients": []string{name}, "scopes": scopes}
	if id != "" {
		return Ref{ID: id}, call(ctx, "PUT", endpoint+url.PathEscape(id), pat, payload, nil)
	}
	var created Ref
	err := call(ctx, "POST", endpoint+url.PathEscape(resource), pat, payload, &created)
	if err == nil && created.ID == "" {
		return Ref{}, ErrRequest
	}
	return created, err
}
func (k Keycloak) DeleteClientPolicy(ctx context.Context, pat, id string) error {
	if id == "" {
		return ErrRequest
	}
	return call(ctx, "DELETE", k.authorizationIssuer()+"/authz/protection/uma-policy/"+url.PathEscape(id), pat, nil, nil)
}
