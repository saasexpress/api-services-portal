package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type keycloak struct {
	ctx                                    context.Context
	http                                   *http.Client
	issuer, admin, clientID, secret, token string
}

func (k *keycloak) login() error {
	req, err := http.NewRequestWithContext(k.ctx, http.MethodPost, k.issuer+"/protocol/openid-connect/token", strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return err
	}
	req.SetBasicAuth(k.clientID, k.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := k.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Keycloak client login returned %s", res.Status)
	}
	var token struct {
		Access string `json:"access_token"`
	}
	if err = json.NewDecoder(res.Body).Decode(&token); err != nil {
		return err
	}
	if token.Access == "" {
		return errors.New("Keycloak returned an empty access token")
	}
	k.token = token.Access
	return nil
}

func (k *keycloak) get(endpoint string, v any) error {
	req, err := http.NewRequestWithContext(k.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		req.Header.Set("Authorization", "Bearer "+k.token)
		res, err := k.http.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			res.Body.Close()
			if err = k.login(); err != nil {
				return err
			}
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("GET %s returned %s", req.URL.Path, res.Status)
		}
		if err = json.NewDecoder(res.Body).Decode(v); err != nil {
			return fmt.Errorf("decode %s: %w", req.URL.Path, err)
		}
		return nil
	}
	return errors.New("Keycloak access denied")
}

// Continue to an empty page because servers may cap max below the requested value.
func pages[T any](k *keycloak, endpoint string, dest *[]T) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("max", "100")
	seen := map[string]bool{}
	for {
		q.Set("first", fmt.Sprint(len(*dest)))
		u.RawQuery = q.Encode()
		var rows []T
		if err = k.get(u.String(), &rows); err != nil {
			return err
		}
		if rows == nil {
			return fmt.Errorf("unexpected null result at %s", u.Path)
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			data, _ := json.Marshal(row)
			if seen[string(data)] {
				return fmt.Errorf("duplicate row at %s, freeze source writes and verify pagination", u.Path)
			}
			seen[string(data)] = true
		}
		*dest = append(*dest, rows...)
	}
}

type adminResource struct {
	resource
	Linked    []ref  `json:"scopes"`
	IconURI   string `json:"icon_uri"`
	AdminIcon string `json:"iconUri"`
}
type adminPolicy struct {
	policy
	Config map[string]string `json:"config"`
}
type umaPolicy struct {
	policy
	Roles     json.RawMessage `json:"roles"`
	Condition string          `json:"condition"`
}

func (k *keycloak) links(base, id, kind string) ([]string, error) {
	if !identifier(id) {
		return nil, errors.New("invalid policy ID")
	}
	var rows []struct {
		ID       string
		Resource string `json:"_id"`
	}
	if err := k.get(base+"/policy/"+url.PathEscape(id)+"/"+kind, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fmt.Errorf("missing %s on %s", kind, id)
	}
	ids := []string{}
	for _, r := range rows {
		if kind == "resources" {
			r.ID = r.Resource
		}
		if !identifier(r.ID) {
			return nil, fmt.Errorf("missing ID for %s on %s", kind, id)
		}
		ids = append(ids, r.ID)
	}
	return ids, nil
}

func exportKeycloak(ctx context.Context, a archive, clientID, secret string) (state, []string, error) {
	var s state
	if clientID == "" || secret == "" {
		return s, nil, errors.New("set GWA_RES_SVR_CLIENT_ID and GWA_RES_SVR_CLIENT_SECRET")
	}
	host, realm, _ := strings.Cut(a.Issuer, "/realms/")
	k := &keycloak{ctx: ctx, issuer: a.Issuer, admin: host + "/admin/realms/" + realm + "/clients/", clientID: clientID, secret: secret,
		http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if err := k.login(); err != nil {
		return s, nil, err
	}
	base := k.admin + url.PathEscape(a.Client) + "/authz/resource-server"
	protection := a.Issuer + "/authz/protection"
	var server struct{ ID, Name, PolicyEnforcementMode, DecisionStrategy string }
	if err := k.get(base, &server); err != nil {
		return s, nil, err
	}
	if server.ID != a.Client || server.Name != clientID || server.PolicyEnforcementMode != "ENFORCING" || server.DecisionStrategy != "AFFIRMATIVE" {
		return s, nil, errors.New("resource server mismatch or unsupported enforcement mode, expected the requested ENFORCING/AFFIRMATIVE client")
	}
	var resources []adminResource
	var policies []adminPolicy
	var uma []umaPolicy
	if err := pages(k, base+"/scope", &s.Scopes); err != nil {
		return s, nil, err
	}
	if err := pages(k, base+"/resource", &resources); err != nil {
		return s, nil, err
	}
	for _, row := range resources {
		if row.Owner.ID != a.Client {
			return s, nil, fmt.Errorf("resource %q is not owned by this resource server", row.ID)
		}
		row.Scopes = append([]ref{}, row.Linked...)
		row.Icon = row.IconURI
		if row.Icon == "" {
			row.Icon = row.AdminIcon
		}
		s.Resources = append(s.Resources, row.resource)
	}
	if err := pages(k, protection+"/permission/ticket?returnNames=true", &s.Grants); err != nil {
		return s, nil, err
	}
	if err := pages(k, base+"/policy", &policies); err != nil {
		return s, nil, err
	}
	if err := pages(k, protection+"/uma-policy", &uma); err != nil {
		return s, nil, err
	}
	notes, err := k.translate(base, &s, policies, uma)
	return s, notes, err
}

func (k *keycloak) translate(base string, s *state, policies []adminPolicy, uma []umaPolicy) ([]string, error) {
	var notes []string
	var err error
	clientNames := map[string]string{}
	for _, entry := range policies {
		p := entry.policy
		if (p.Type == "group" || p.Type == "user" || p.Type == "client") && len(entry.Config) != 1 {
			return nil, fmt.Errorf("unexpected constraints on %s policy %s", p.Type, p.ID)
		}
		switch p.Type {
		case "group":
			err = json.Unmarshal([]byte(entry.Config["groups"]), &p.Groups)
		case "user":
			err = json.Unmarshal([]byte(entry.Config["users"]), &p.Users)
		case "client":
			var ids []string
			if err = json.Unmarshal([]byte(entry.Config["clients"]), &ids); err != nil {
				return nil, err
			}
			for _, id := range ids {
				if !identifier(id) {
					return nil, fmt.Errorf("invalid client reference on %s", p.ID)
				}
				if clientNames[id] == "" {
					var client struct {
						ClientID string `json:"clientId"`
					}
					if err = k.get(k.admin+url.PathEscape(id), &client); err != nil {
						return nil, err
					}
					clientNames[id] = client.ClientID
				}
				p.Clients = append(p.Clients, clientNames[id])
			}
		case "scope":
			if len(entry.Config) > 0 {
				return nil, fmt.Errorf("unsupported scope permission configuration for %s", p.ID)
			}
			p.Resources, err = k.links(base, p.ID, "resources")
			if err == nil {
				p.Scopes, err = k.links(base, p.ID, "scopes")
			}
			if err == nil {
				p.Policies, err = k.links(base, p.ID, "associatedPolicies")
			}
			if err == nil && len(p.Scopes) == 0 {
				return nil, fmt.Errorf("scope permission %s has no explicit scopes", p.ID)
			}
		case "role", "resource":
			if err = k.checkDefault(base, s, entry, policies); err != nil {
				return nil, err
			}
			notes = append(notes, "Excluded unscoped Keycloak "+p.Name+" "+p.ID)
			continue
		default:
			return nil, fmt.Errorf("unsupported policy type %q on %s", p.Type, p.ID)
		}
		if err != nil {
			return nil, fmt.Errorf("policy %s: %w", p.ID, err)
		}
		s.Policies = append(s.Policies, p)
	}
	for _, entry := range uma {
		p := entry.policy
		if (len(entry.Roles) > 0 && string(entry.Roles) != "[]") || entry.Condition != "" ||
			len(p.Groups) > 0 || p.Type != "uma" || p.Logic != "POSITIVE" || p.Owner == "" ||
			(p.Strategy != "UNANIMOUS" && p.Strategy != "AFFIRMATIVE") {
			return nil, fmt.Errorf("unsupported UMA policy %s", p.ID)
		}
		targets, err := k.links(base, p.ID, "resources")
		if err != nil {
			return nil, err
		}
		if len(targets) != 1 || len(p.Scopes) == 0 {
			return nil, fmt.Errorf("UMA policy %s must have one resource and explicit scopes", p.ID)
		}
		p.Resource = targets[0]
		if !slices.ContainsFunc(s.Resources, func(r resource) bool { return r.ID == p.Resource && r.Owner.ID == p.Owner }) {
			return nil, fmt.Errorf("UMA policy %s has missing resource or mismatched owner", p.ID)
		}
		if len(p.Users) > 0 {
			if !ticketPolicy(p, s.Grants) {
				return nil, fmt.Errorf("unmatched UMA user policy %s, review separately", p.ID)
			}
			notes = append(notes, "Represented generated UMA policy "+p.ID+" by its granted ticket(s)")
			continue
		}
		s.Policies = append(s.Policies, p)
	}
	return notes, nil
}

// Keycloak automatically creates a UUID-named user policy for a granted
// permission ticket. A second Cedar binding would survive ticket revocation.
var generatedName = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func ticketPolicy(p policy, grants []grant) bool {
	if len(p.Users) != 1 || len(p.Clients) != 0 || !generatedName.MatchString(p.Name) {
		return false
	}
	for _, scope := range p.Scopes {
		if !slices.ContainsFunc(grants, func(g grant) bool {
			return g.Granted != nil && *g.Granted && g.ScopeName == scope && g.Resource == p.Resource && g.Owner == p.Owner && g.RequesterName == p.Users[0]
		}) {
			return false
		}
	}
	return true
}

// The Portal's built-in default resource type carries no Cedar actions.
// Refuse to ignore either default policy when it can affect a scoped resource.
func (k *keycloak) checkDefault(base string, s *state, p adminPolicy, all []adminPolicy) error {
	invalid := fmt.Errorf("unsupported %s policy %s (%s)", p.Type, p.ID, p.Name)
	if p.Type == "role" && p.Name == "Default Policy" {
		for _, q := range all {
			if q.Type == "resource" && q.Name == "Default Permission" {
				return nil
			}
		}
		return invalid
	}
	typ := "urn:" + k.clientID + ":resources:default"
	if p.Type != "resource" || p.Name != "Default Permission" || p.Config["defaultResourceType"] != typ {
		return invalid
	}
	for _, r := range s.Resources {
		if r.Type == typ && len(r.Scopes) > 0 {
			return invalid
		}
	}
	resources, err := k.links(base, p.ID, "resources")
	if err != nil {
		return err
	}
	linked, err := k.links(base, p.ID, "associatedPolicies")
	if err != nil {
		return err
	}
	if len(resources) != 0 || len(linked) != 1 {
		return invalid
	}
	for _, q := range all {
		if q.ID == linked[0] && q.Type == "role" && q.Name == "Default Policy" {
			return nil
		}
	}
	return invalid
}
