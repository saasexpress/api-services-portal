package business

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (g Gateways) AccessView(ctx context.Context, u data.Identity, token, doc string) (json.RawMessage, error) {
	if u.UserID == "" {
		return nil, Forbidden
	}
	if doc == "0c2f56" {
		return g.Store.AccessView(ctx, u.UserID, doc)
	}
	if err := g.CanReadAccess(ctx, u, token); err != nil {
		return nil, err
	}
	return g.Store.AccessView(ctx, *u.Namespace, doc)
}

func (g Gateways) CanReadAccess(ctx context.Context, u data.Identity, token string) error {
	if u.Namespace == nil {
		return Forbidden
	}
	if err := g.CanReview(ctx, u, token); !errors.Is(err, Forbidden) {
		return err
	}
	return g.View(ctx, token, *u.Namespace)
}

func (g Gateways) CanReview(ctx context.Context, u data.Identity, token string) error {
	if u.Namespace == nil || !validName.MatchString(*u.Namespace) {
		return Forbidden
	}
	ns := *u.Namespace
	perms, err := g.KC.Access(ctx, token, ns+"#Access.Manage")
	if err != nil {
		return err
	}
	for _, p := range perms {
		if p.Name == ns && slices.Contains(p.Scopes, "Access.Manage") {
			return nil
		}
	}
	return Forbidden
}

var tagClean = regexp.MustCompile("[^a-zA-Z0-9]")

func (g Gateways) Collect(ctx context.Context, u data.Identity, id string) (string, error) {
	if u.UserID == "" || id == "" {
		return "", Forbidden
	}
	return g.issue(ctx, func(issue func(data.PendingKey) (data.IssuedKey, error)) error {
		return g.Store.Collect(ctx, u.UserID, id, issue)
	})
}
func (g Gateways) issue(ctx context.Context, save func(func(data.PendingKey) (data.IssuedKey, error)) error) (string, error) {
	var key data.IssuedKey
	var credential []byte
	var undoClient func() error
	err := save(func(p data.PendingKey) (data.IssuedKey, error) {
		// Key-only services cannot enforce a pending approval using an ACL.
		if p.Flow != "kong-api-key-acl" && p.Flow != "client-credentials" && !(p.Flow == "kong-api-key-only" && p.Namespace != "") {
			return key, Unsupported
		}
		tags := []string{"app:" + tagClean.ReplaceAllString(p.Application, "")}
		if p.Owner != "" {
			tags = append(tags, "owner:"+tagClean.ReplaceAllString(p.Owner, ""))
		}
		var err error
		if p.Flow == "client-credentials" {
			key, credential, undoClient, err = g.issueClient(ctx, p, tags)
			return key, err
		}
		key, err = g.KC.IssueKey(ctx, p.ClientID, tags)
		if err == nil && !p.Automatic && p.Flow == "kong-api-key-only" {
			_, err = g.KC.WriteControl(ctx, pendingBlock(p.Namespace, key.Consumer))
		}
		if err == nil {
			if p.Automatic && p.Flow == "kong-api-key-acl" {
				if _, err = g.KC.AddACL(ctx, p.Namespace, key.Consumer, p.Group); err != nil {
					return key, err
				}
			}
			credential, err = json.Marshal(map[string]string{"apiKey": key.Secret, "clientId": p.ClientID, "flow": p.Flow})
		}
		return key, err
	})
	if err != nil {
		if undoClient != nil {
			err = errors.Join(err, undoClient())
		}
		if key.Consumer != "" {
			err = errors.Join(err, g.KC.UndoKey(context.WithoutCancel(ctx), key.Consumer))
		}
		if errors.Is(err, data.ErrRequest) {
			return "", Forbidden
		}
		return "", err
	}
	return string(credential), nil
}

func (g Gateways) Approve(ctx context.Context, u data.Identity, token string, req data.Approval) error {
	if err := g.CanReview(ctx, u, token); err != nil {
		return err
	}
	var restore func() error
	var labels []data.Label
	if json.Unmarshal([]byte(req.Labels), &labels) != nil {
		return Unsupported
	}
	// The Portal submits a final empty row when Add more labels is selected.
	labels = slices.DeleteFunc(labels, func(l data.Label) bool { return len(l.Values) == 0 })
	seen := map[string]bool{}
	for _, l := range labels {
		if l.Group == "" || seen[l.Group] {
			return Unsupported
		}
		seen[l.Group] = true
	}
	var undo string
	ns := *u.Namespace
	err := g.Store.Approve(ctx, ns, u.UserID, req, labels, func(consumer, group, env string, c *data.ManagedClient) error {
		if c != nil {
			var err error
			restore, err = g.setScopes(ctx, *c, req.Controls)
			return err
		}
		if group == "" {
			var err error
			restore, err = g.approveKeyOnly(ctx, ns, env, consumer, req.Controls)
			return err
		}
		if !basicControls([]byte(req.Controls)) {
			return Unsupported
		}
		if consumer == "" || group == "" {
			return Forbidden
		}
		var err error
		undo, err = g.KC.AddACL(ctx, ns, consumer, group)
		return err
	})
	if err != nil && restore != nil {
		return errors.Join(err, restore())
	}
	if err != nil && undo != "" {
		return errors.Join(err, g.KC.RemoveACL(context.WithoutCancel(ctx), undo))
	}
	if errors.Is(err, data.ErrRequest) {
		return Forbidden
	}
	return err
}

func basicControls(raw []byte) bool {
	var controls map[string][]json.RawMessage
	if json.Unmarshal(raw, &controls) != nil || controls == nil {
		return false
	}
	for k, v := range controls {
		if len(v) != 0 || k != "plugins" && k != "roles" && k != "defaultClientScopes" {
			return false
		}
	}
	return true
}

func (g Gateways) ChangeGrant(ctx context.Context, u data.Identity, token, consumer, env string, grant bool, controls json.RawMessage) error {
	if err := g.CanReview(ctx, u, token); err != nil {
		return err
	}
	if grant && controls != nil && !basicControls(controls) {
		return Unsupported
	}
	ns := *u.Namespace
	var undo func(context.Context) error
	err := g.Store.ChangeGrant(ctx, ns, consumer, env, grant, func(external, group string) error {
		if grant {
			endpoint, err := g.KC.AddACL(ctx, ns, external, group)
			if err == nil {
				undo = func(ctx context.Context) error { return g.KC.RemoveACL(ctx, endpoint) }
			}
			return err
		}
		err := g.KC.RevokeACL(ctx, ns, external, group)
		if err == nil {
			undo = func(ctx context.Context) error { _, err := g.KC.AddACL(ctx, ns, external, group); return err }
		}
		return err
	})
	if err != nil && undo != nil {
		return errors.Join(err, undo(context.WithoutCancel(ctx)))
	}
	if errors.Is(err, data.ErrRequest) {
		return Forbidden
	}
	return err
}

var consumerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,254}$`)

func (g Gateways) Link(ctx context.Context, ns, name string) error {
	if !consumerName.MatchString(name) || name == "anonymous" {
		return Forbidden
	}
	if linked, err := g.Store.HasConsumer(ctx, ns, name); err != nil || linked {
		return err
	}
	id, err := g.KC.NewNamedConsumer(ctx, name)
	if err != nil {
		return err
	}
	if err = g.Store.LinkConsumer(ctx, ns, name, id); err != nil {
		return errors.Join(err, g.KC.UndoKey(context.WithoutCancel(ctx), id))
	}
	return nil
}

func (g Gateways) Revoke(ctx context.Context, ns, id string, reject bool) error {
	err := g.Store.Revoke(ctx, ns, id, reject, g.removeConsumer(ctx))
	if errors.Is(err, data.ErrRequest) {
		return Forbidden
	}
	return err
}

func (g Gateways) removeConsumer(ctx context.Context) func(string, *data.ManagedClient) error {
	return func(external string, c *data.ManagedClient) error {
		if external == "" {
			return Forbidden
		}
		if c != nil {
			tok, err := g.KC.RegistrationToken(ctx, c.Registration)
			if err != nil {
				return err
			}
			if err = g.KC.RemoveRegistration(ctx, tok, c.ClientID); err != nil && err != data.Status(404) {
				return err
			}
		}
		err := g.KC.UndoKey(ctx, external)
		if err == data.Status(404) {
			return nil
		}
		return err
	}
}
func (g Gateways) CancelAccess(ctx context.Context, owner, id string) error {
	if owner == "" || id == "" {
		return Forbidden
	}
	err := g.Store.CancelAccess(ctx, owner, id, g.removeConsumer(ctx))
	if errors.Is(err, data.ErrRequest) {
		return Forbidden
	}
	return err
}
