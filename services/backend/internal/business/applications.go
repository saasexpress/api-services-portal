package business

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

type AccessStore interface {
	UpdateJWT(context.Context, string, string, data.ClientControls, func(data.Rotation) error) error
	ConsumerAuth(context.Context, string, string, string) (data.ManagedClient, error)
	ConsumerEnvironments(context.Context, string, string) ([]string, error)
	IssueGateway(context.Context, string, string, data.IssueInput, func(data.PendingKey) (data.IssuedKey, error)) error
	RotateGateway(context.Context, string, string, string, func(data.Rotation) (string, error)) error
	CancelAccess(context.Context, string, string, func(string, *data.ManagedClient) error) error
	Targets(context.Context, string, string) ([]data.Target, error)
	ControlConsumer(context.Context, string, string, string, bool) (string, string, error)
	Rotate(context.Context, string, string, func(data.Rotation) error) error
	CancelRequest(context.Context, string, string) error
	Revoke(context.Context, string, string, bool, func(string, *data.ManagedClient) error) error
	HasConsumer(context.Context, string, string) (bool, error)
	LinkConsumer(context.Context, string, string, string) error
	EditClient(context.Context, string, string, string, string, func(data.ManagedClient) error) error
	ClientDetails(context.Context, string, string, string, bool) (json.RawMessage, error)
	Consumer(context.Context, string, string) (json.RawMessage, error)
	GrantOptions(context.Context, string) (json.RawMessage, error)
	ChangeGrant(context.Context, string, string, string, bool, func(string, string) error) error
	SaveLabels(context.Context, string, string, []data.Label) error
	LabelGroups(context.Context, string) ([]string, error)
	FilterConsumers(context.Context, string, []string, []string, ...data.LabelFilter) (json.RawMessage, error)
	Approve(context.Context, string, string, data.Approval, []data.Label, func(string, string, string, *data.ManagedClient) error) error
	ReviewDetails(context.Context, string, string, string) (json.RawMessage, error)
	Collect(context.Context, string, string, func(data.PendingKey) (data.IssuedKey, error)) error
	AccessView(context.Context, string, string) (json.RawMessage, error)
	Submit(context.Context, data.AccessRequest) (string, *string, error)
}

type ApplicationStore interface {
	ConsumerProvider(context.Context, string, string) (string, string, error)
	ReviewRecord(context.Context, string, string) (map[string]any, error)
	LegacyList(context.Context, string, string, string, string, int, int) (json.RawMessage, error)
	UpdateEmail(context.Context, data.Identity, string) error
	PersonalAccess(context.Context, string, string, bool) (json.RawMessage, error)
	PendingRequests(context.Context, string, bool) (json.RawMessage, error)
	AccessConsumer(context.Context, string, string) (string, error)
	Applications(context.Context, string, bool) (json.RawMessage, error)
	CreateApplication(context.Context, string, string, data.ApplicationInput) (json.RawMessage, error)
	UpdateApplication(context.Context, string, string, data.ApplicationInput) (json.RawMessage, error)
	DeleteApplication(context.Context, string, string, func(string, *data.ManagedClient) error) (json.RawMessage, error)
	Form(context.Context, string, string, string) (map[string]any, error)
}

func (g Gateways) Application(ctx context.Context, u data.Identity, token, op, id string, input data.ApplicationInput) (map[string]any, error) {
	if u.UserID == "" {
		return nil, Forbidden
	}
	if op == "form" {
		ns := ""
		if u.Namespace != nil && g.Manage(ctx, token, *u.Namespace) == nil {
			ns = *u.Namespace
		}
		form, err := g.Store.Form(ctx, u.UserID, id, ns)
		if err != nil {
			return nil, err
		}
		form["allTemporaryIdentities"] = []map[string]string{{"id": u.ID, "userId": u.UserID, "name": u.Name, "username": u.Username, "email": u.Email, "providerUsername": u.ProviderUsername}}
		return form, nil
	}
	var out json.RawMessage
	var err error
	input.Name = strings.TrimSpace(input.Name)
	if op != "deleteApplication" && input.Name == "" {
		return nil, Forbidden
	}
	switch op {
	case "createApplication":
		appID, _ := Identifier("v3", "application")
		out, err = g.Store.CreateApplication(ctx, u.UserID, appID, input)
	case "updateApplication":
		out, err = g.Store.UpdateApplication(ctx, u.UserID, id, input)
	case "deleteApplication":
		out, err = g.Store.DeleteApplication(ctx, u.UserID, id, g.removeConsumer(ctx))
	default:
		return nil, Unsupported
	}
	return map[string]any{op: out}, err
}

func (g Gateways) Submit(ctx context.Context, u data.Identity, req data.AccessRequest) (map[string]any, error) {
	if u.UserID == "" || req.Requestor != u.UserID {
		return nil, Forbidden
	}
	if strings.TrimSpace(req.Name) == "" || req.ApplicationID == "" || req.ProductEnvironmentID == "" || req.AcceptLegal == nil {
		return nil, data.ErrRequest
	}
	var controls data.ClientControls
	if json.Unmarshal([]byte(req.Controls), &controls) != nil {
		return nil, Unsupported
	}
	if controls.ClientCertificate != "" && !validPublicKey(controls.ClientCertificate) {
		return nil, InvalidCertificate
	}
	raw, _ := json.Marshal(controls)
	req.Controls = string(raw)
	id, terms, err := g.Store.Submit(ctx, req)
	if err == data.ErrFlow {
		return nil, Unsupported
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"acceptLegal": map[string]any{"legalsAgreed": terms}, "createAccessRequest": map[string]string{"id": id}}, nil
}
