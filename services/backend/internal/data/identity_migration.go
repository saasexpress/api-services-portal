package data

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Rename the existing row so application ownership survives a provider's
// username change. Never merge distinct or already-established accounts.
func (s *Store) RenameIdentity(ctx context.Context, previous string, u Identity, transfer func() error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var oldID int
		err := tx.QueryRow(ctx, `select id from "User" where username=$1 and provider=$2 and "providerUserGuid"=$3 and not exists(select from "User" where username=$4) for update`, previous, u.Provider, u.ProviderGUID, u.Username).Scan(&oldID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `update "User" set username=$2 where id=$1`, oldID, u.Username); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `delete from "TemporaryIdentity" where username=$1`, previous); err != nil {
			return err
		}
		return transfer()
	})
}

func (k Keycloak) TransferIdentity(ctx context.Context, previous string, u Identity) error {
	tok, err := k.Login(ctx)
	if err != nil {
		return err
	}
	var users []KeycloakUser
	if err = call(ctx, "GET", k.admin()+"/users?exact=true&username="+url.QueryEscape(previous), tok, nil, &users); err != nil {
		return err
	}
	if len(users) != 1 {
		return ErrRequest
	}
	old := users[0]
	if old.ID == "" || old.ID == u.Sub || !strings.EqualFold(old.Username, previous) || u.ProviderGUID == "" || !slices.Contains(old.Attributes["provider_user_guid"], u.ProviderGUID) || !slices.Contains(old.Attributes["identity_provider"], u.Provider) {
		return ErrRequest
	}
	tickets := func(id string) ([]Ticket, error) {
		var list []Ticket
		err := call(ctx, "GET", k.authorizationIssuer()+"/authz/protection/permission/ticket?returnNames=true&max=1000&requester="+url.QueryEscape(id), tok, nil, &list)
		if len(list) >= 1000 {
			return nil, ErrFlow
		}
		for _, t := range list {
			if t.Requester != id || t.Resource == "" || t.ScopeName == "" || t.ID == "" {
				return nil, ErrRequest
			}
		}
		return list, err
	}
	source, err := tickets(old.ID)
	if err != nil {
		return err
	}
	current, err := tickets(u.Sub)
	if err != nil {
		return err
	}
	// Copy grants first. A retry can resume after a partial transfer without
	// creating a second ticket for an existing scope.
	for _, t := range source {
		if !t.Granted {
			continue
		}
		found := false
		for _, other := range current {
			if other.Resource == t.Resource && other.ScopeName == t.ScopeName {
				if !other.Granted {
					return ErrRequest
				}
				found = true
				break
			}
		}
		if !found {
			if _, err = k.AddTicket(ctx, tok, t.Resource, u.Sub, t.ScopeName); err != nil {
				return err
			}
		}
	}
	for _, t := range source {
		if t.Granted {
			if err = k.RemoveTicket(ctx, tok, t.ID); err != nil {
				return err
			}
		}
	}
	return call(ctx, "PUT", k.admin()+"/users/"+url.PathEscape(old.ID), tok, map[string]bool{"enabled": false}, nil)
}
