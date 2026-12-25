package business

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

type RuntimeStore interface {
	RuntimeEndpoint(context.Context, string, string, string, bool) (string, error)
	RuntimeGroups(context.Context, string, bool) (json.RawMessage, error)
	SaveRuntimeGroup(context.Context, string, data.RuntimeGroup) (string, bool, error)
}

var groupName = regexp.MustCompile("^[a-z0-9]{3,8}$")
var BadRuntimeName = errors.New("Runtime Group name must be between 3 and 8 lowercase alpha-numeric characters")
var BadEndpoint = errors.New("A valid SDX Endpoint URL is required for requesting a token")

func (g Gateways) SaveRuntime(ctx context.Context, org string, r data.RuntimeGroup) (string, bool, error) {
	if !groupName.MatchString(r.Name) {
		return "", false, BadRuntimeName
	}
	if r.Environment == "" || !slices.Contains(strings.Split(os.Getenv("SDX_ENVIRONMENTS"), ","), r.Environment) {
		return "", false, data.ErrRequest
	}
	r.Host = r.Name + "." + r.Environment + ".servers.sdx"
	if r.ConsumerEndpoint == "" {
		r.ConsumerEndpoint = "http://internal." + r.Host
	}
	if r.SDXEndpoint == "" {
		r.SDXEndpoint = "https://" + r.Host
	}
	return g.Store.SaveRuntimeGroup(ctx, org, r)
}
func (g Gateways) RuntimeToken(ctx context.Context, org, name, env string) (string, error) {
	endpoint, err := g.Store.RuntimeEndpoint(ctx, org, name, env, false)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return "", BadEndpoint
	}
	return data.CertToken(ctx, org, name, env)
}
