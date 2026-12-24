package data

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Ticket struct {
	ID             string `json:"id"`
	Owner          string `json:"owner"`
	OwnerName      string `json:"ownerName"`
	Requester      string `json:"requester"`
	RequesterName  string `json:"requesterName"`
	RequesterEmail string `json:"requesterEmail"`
	Resource       string `json:"resource"`
	ResourceName   string `json:"resourceName"`
	Scope          string `json:"scope"`
	ScopeName      string `json:"scopeName"`
	Granted        bool   `json:"granted"`
}

type KeycloakUser struct {
	ID, Email, FirstName, LastName, Username string
	Enabled                                  bool
	Attributes                               map[string][]string
}

func (k Keycloak) FindIDIR(ctx context.Context, pat, email string) (string, error) {
	var users []KeycloakUser
	err := call(ctx, "GET", k.admin()+"/users?exact=true&email="+url.QueryEscape(email), pat, nil, &users)
	if err != nil {
		return "", err
	}
	if len(users) == 0 {
		return "", errors.New("no exact Keycloak email match")
	}
	var matches []KeycloakUser
	for _, user := range users {
		if user.Enabled && user.ID != "" && strings.EqualFold(user.Email, email) && slices.Contains(user.Attributes["identity_provider"], "idir") {
			matches = append(matches, user)
		}
	}
	switch len(matches) {
	case 0:
		return "", errors.New("IDIR user not found")
	case 1:
		return matches[0].ID, nil
	case 2:
		// Before the first sign-in under the GUID-based username, both aliases
		// can be enabled. Keep grants together on the legacy subject until transfer.
		for i, old := range matches {
			newer := matches[1-i]
			ids := old.Attributes["provider_user_guid"]
			names := newer.Attributes["provider_username"]
			if old.ID == newer.ID || len(ids) != 1 || ids[0] == "" || len(names) != 1 || names[0] == "" ||
				!slices.Equal(ids, newer.Attributes["provider_user_guid"]) ||
				!strings.EqualFold(old.Username, names[0]+"@idir") ||
				!strings.EqualFold(newer.Username, ids[0]+"@"+names[0]) {
				continue
			}
			return old.ID, nil
		}
	}
	return "", errors.New("ambiguous IDIR user")
}

func (k Keycloak) Tickets(ctx context.Context, pat, resource string) ([]Ticket, error) {
	items := []Ticket{}
	err := call(ctx, "GET", k.authorizationIssuer()+"/authz/protection/permission/ticket?returnNames=true&resourceId="+url.QueryEscape(resource), pat, nil, &items)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.Resource != resource {
			return nil, errors.New("unexpected permission resource")
		}
	}
	return items, nil
}

func (k Keycloak) Enrich(ctx context.Context, pat string, items []Ticket) error {
	users := map[string]KeycloakUser{}
	for i, t := range items {
		user, ok := users[t.Requester]
		if !ok {
			err := call(ctx, "GET", k.admin()+"/users/"+url.PathEscape(t.Requester), pat, nil, &user)
			if err != nil && err != Status(404) {
				return err
			}
			users[t.Requester] = user
		}
		items[i].RequesterEmail = user.Email
		name := strings.TrimSpace(user.FirstName + " " + user.LastName)
		if values := user.Attributes["display_name"]; name == "" && len(values) > 0 {
			name = values[0]
		}
		if name != "" {
			items[i].RequesterName = name
		}
	}
	return nil
}

func (k Keycloak) AddTicket(ctx context.Context, pat, resource, requester, scope string) (Ref, error) {
	var t Ref
	err := call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/permission/ticket", pat, map[string]any{"resource": resource, "requester": requester, "scopeName": scope, "granted": true}, &t)
	return t, err
}

func (k Keycloak) RemoveTicket(ctx context.Context, pat, id string) error {
	if id == "" {
		return errors.New("missing ticket id")
	}
	return call(ctx, "DELETE", k.authorizationIssuer()+"/authz/protection/permission/ticket/"+url.PathEscape(id), pat, nil, nil)
}

func (s *Store) TicketNames(ctx context.Context, tickets []Ticket) error {
	for i, t := range tickets {
		var name, email string
		err := s.QueryRow(ctx, `select coalesce(name,''),coalesce(email,'') from "User" where username=$1`, t.RequesterName).Scan(&name, &email)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if name != "" {
			tickets[i].RequesterName = name
		}
		if email != "" {
			tickets[i].RequesterEmail = email
		}
	}
	return nil
}
