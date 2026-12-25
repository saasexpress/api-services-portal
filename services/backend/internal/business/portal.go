package business

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

//go:embed roles.json
var Roles json.RawMessage

type Directory interface {
	ServiceReportRows(context.Context, string) ([]map[string]any, error)
	ConsumerReport(context.Context, string, bool) ([]map[string]any, error)
	IssuerOwner(context.Context, string) (string, error)
	SameSharedIssuer(context.Context, map[string]string) (bool, error)
	SDXStore
	WriteOrganization(context.Context, data.OrgRecord) (string, bool, error)
	OrgDatasets(context.Context, string, string) ([]json.RawMessage, error)
	RemoveOrgDraft(context.Context, string, string) (string, error)
	Issuers(context.Context, string, string, string, bool) ([]map[string]any, error)
	SaveIssuer(context.Context, string, string, string, map[string]string) (string, error)
	DeleteIssuer(context.Context, string, string) (string, error)
	Ping(context.Context) error
	ApplicationStore
	AccessStore
	SessionStore
	CatalogStore
	GatewayStore
	ProductStore
}

type SessionStore interface {
	RenameIdentity(context.Context, string, data.Identity, func() error) error
	Start(context.Context, string, data.Identity) error
	Session(context.Context, string, string) (data.Identity, error)
	Switch(context.Context, string, string, string, []string, []string) error
	End(context.Context, string) error
}

type CatalogStore interface {
	ContentList(context.Context, string) (json.RawMessage, error)
	SaveContent(context.Context, string, data.Content) (string, bool, error)
	DeleteContent(context.Context, string, string) (string, error)
	Products(context.Context, string, bool) ([]data.Entry, error)
	Docs(context.Context, string) (json.RawMessage, error)
	RouteNames(context.Context) (map[string]bool, error)
	Organizations(context.Context) ([]data.Organization, error)
	Units(context.Context, string) ([]data.Unit, error)
	Lookup(context.Context, string, string, *int32) (json.RawMessage, error)
}

type GatewayStore interface {
	DeleteAccount(context.Context, string, string, string, func(string, string) error) error
	OrganizationActivities(context.Context, []string, data.ActivityFilter) ([]map[string]any, error)
	Activities(context.Context, string, data.ActivityFilter) ([]map[string]any, error)
	TicketNames(context.Context, []data.Ticket) error
	OrganizationPair(context.Context, string, string) (data.Unit, data.Unit, error)
	Accounts(context.Context, string, bool) (json.RawMessage, error)
	SaveAccount(context.Context, data.Account, string, string) error
	RemoveGatewayWithAccounts(context.Context, string, string, func(string, string) error, func() error) error
	Activity(context.Context, string, string, string) error
	GatewayEvent(context.Context, string, string, string, string, string) error
	EnvironmentID(context.Context, string) (string, error)
}

type ProductStore interface {
	RemoveCatalogItem(context.Context, string, string, bool) (string, error)
	Draft(context.Context, string, string) (json.RawMessage, error)
	DeleteInactive(context.Context, string, string, bool) (string, error)
	ServiceViews(context.Context, string, string) ([]map[string]any, error)
	Metrics(context.Context, string, string, string, []string) (json.RawMessage, error)
	EnvironmentIssuer(context.Context, string, string, string) (string, error)
	Preview(context.Context, string, bool, string) ([]data.Entry, error)
	ExportProducts(context.Context, string) (json.RawMessage, error)
	ManagedProducts(context.Context, string) (json.RawMessage, error)
	EditProduct(context.Context, string, string, string, bool, *string) error
	PublishBound(context.Context, string, data.PublicProduct, map[string]string) (string, bool, error)
	PublishPublic(context.Context, string, string, string, data.PublicProduct) (string, bool, error)
	WriteProduct(context.Context, string, json.RawMessage) (string, bool, error)
	WriteDraft(context.Context, string, json.RawMessage) (string, bool, error)
	ServiceList(context.Context, string, []data.Service) (json.RawMessage, error)
	Owned(context.Context, string, string) (json.RawMessage, error)
	NewEnvironment(context.Context, string, string, string, string) (string, error)
	ServiceKey(context.Context, string, string) (string, error)
	UpdateEnvironment(context.Context, string, string, string, string, data.Environment) (string, error)
}

func Identifier(version, kind string) (string, bool) {
	size := map[string]int{"environment": 8, "application": 11, "product": 12, "gateway": 5}[kind]
	if size == 0 || kind == "gateway" && version != "v3" {
		return "", version == "v1"
	}
	var b [6]byte
	rand.Read(b[:])
	id := hex.EncodeToString(b[:])[:size]
	if kind == "gateway" {
		return "gw-" + id, true
	}
	return strings.ToUpper(id), true
}
