package controllers

import (
	"context"
	"embed"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	cedar "github.com/cedar-policy/cedar-go"
)

const (
	r0       = "SDX.R0.00"
	r1       = "SDX.R1.00"
	consumer = "sdx-p2p-consumer.r1"
	provider = "sdx-p2p-provider.r1"
	access   = "sdx-p2p-consumer-access.r1"
)

//go:embed policies/*.cedar
var files embed.FS
var policies = map[string]*cedar.PolicySet{}

func init() {
	for version, path := range map[string]string{r0: "policies/R0.cedar", r1: "policies/R1.cedar"} {
		raw, err := files.ReadFile(path)
		if err != nil {
			panic(err)
		}
		policies[version], err = cedar.NewPolicySetFromBytes(path, raw)
		if err != nil {
			panic(err)
		}
	}
}

func field(m M, keys ...string) string {
	for _, k := range keys[:len(keys)-1] {
		m = obj(m[k])
	}
	return str(m[keys[len(keys)-1]])
}

func has(m M, k string) bool { _, ok := m[k]; return ok }
func fallback(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func conflict(msg string) error { return problem{409, msg} }
func invalid(msg string) error  { return problem{422, msg} }
func (s *Server) get(ctx context.Context, path string) (M, error) {
	var out M
	err := s.SDX.Do(ctx, "GET", path, nil, &out)
	if err == nil && out == nil {
		err = problem{502, "Empty upstream response"}
	}
	return out, err
}

func (s *Server) rows(ctx context.Context, path string) ([]M, error) {
	var rows []M
	err := s.SDX.Do(ctx, "GET", path, nil, &rows)
	if rows == nil && err == nil {
		err = problem{502, "Missing list"}
	}
	return rows, err
}

func (s *Server) service(ctx context.Context, id string) (M, error) {
	return s.get(ctx, "catalog/services/"+esc(id))
}

func (s *Server) baseline(ctx context.Context, version string, svc M) (M, error) {
	c, p := M{"sign": M{}, "verify": M{}}, M{"mtlsAuth": M{}, "mtlsAcl": M{}, "sign": M{}, "verify": M{}}
	resources := M{
		"clientResources":  M{"gatewayPatterns": M{consumer: M{"upgrades": c}}},
		"serviceResources": M{"gatewayPatterns": M{provider: M{"upgrades": p}}},
	}
	switch version {
	case r0:
		c["counterSign"] = M{}
		p["counterSign"] = M{}
	case r1:
		_, err := s.secure(ctx, resources, svc, obj(svc["subsystem"]), false)
		if err != nil {
			return nil, err
		}
	default:
		return nil, bad("Unknown policy")
	}
	return resources, nil
}

var runtimeID = regexp.MustCompile(`^[A-Z0-9]+\.[A-Z0-9]+\.[a-z0-9]{3,8}$`)

func canonical(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}

func same(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func patterns(m M, side string) M { return obj(obj(m[side+"Resources"])["gatewayPatterns"]) }

// secure derives R1 settings from the configured environment and live catalog.
// Updates may refresh scopes and normalize legacy audiences, but cannot
// override the exchange issuer, provider identity or required controls.
func (s *Server) secure(ctx context.Context, m, svc, requester M, strict bool) ([]string, error) {
	env := str(svc["environment"])
	cfg := s.Envs[env]
	endpoint := canonical(cfg.Endpoint)
	valid := false
	issuers := []string{}
	for _, raw := range cfg.Issuers {
		issuer := canonical(raw)
		if issuer == "" {
			return nil, problem{500, "Invalid issuer"}
		}
		if strings.HasPrefix(endpoint, issuer+"/") || endpoint == issuer {
			valid = true
		}
		if !slices.Contains(issuers, issuer) {
			issuers = append(issuers, issuer)
		}
	}
	if !valid || !runtimeID.MatchString(cfg.Override) || strings.TrimSpace(cfg.Exchange) == "" {
		return nil, problem{500, "Invalid R1 configuration"}
	}
	zone := field(svc, "subsystem", "privacyZone")
	if zone == "" || strings.Join(strings.Fields(zone), "") != zone || requester["privacyZone"] != zone ||
		field(svc, "subsystem", "clientId") == "" ||
		requester["clientId"] != field(svc, "subsystem", "clientId") {
		return nil, bad("Provider identity or privacy zone mismatch")
	}
	catalog, err := s.rows(ctx, "catalog/scopes")
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, row := range catalog {
		for _, v := range arr(row["services"]) {
			if obj(v)["environment"] == env {
				n := strings.TrimSpace(str(row["name"]))
				if n == "" || len(strings.Fields(n)) != 1 {
					return nil, problem{500, "Invalid scope"}
				}
				names[n] = true
			}
		}
	}
	scopes := slices.Sorted(maps.Keys(names))
	if len(scopes) == 0 {
		return nil, problem{500, "Missing catalog scopes"}
	}
	cp, sp := patterns(m, "client"), patterns(m, "service")
	c, p := obj(cp[consumer]), obj(sp[provider])
	if c == nil || p == nil || has(obj(cp[access]), "integrationClientId") {
		return nil, bad("Invalid managed patterns")
	}
	if !has(cp, access) {
		cp[access] = M{}
	}
	for _, side := range []M{c, p} {
		if has(side, "clientRuntimeOverride") && side["clientRuntimeOverride"] != cfg.Override {
			return nil, bad("Invalid runtime override")
		}
		side["clientRuntimeOverride"] = cfg.Override
	}
	cu, pu := obj(c["upgrades"]), obj(p["upgrades"])
	if cu == nil || pu == nil || has(pu, "tokenExchange") {
		return nil, bad("Invalid managed upgrades")
	}
	ct := M{
		"allowedAud":                  cfg.Exchange,
		"allowedIss":                  issuers,
		"consumerMatch":               true,
		"consumerMatchClaim":          "azp",
		"consumerMatchClaimCustomId":  true,
		"consumerMatchIgnoreNotFound": false,
	}
	pt := M{"allowedAud": cfg.Exchange, "allowedIss": issuers, "consumerMatch": false}
	exchange := M{
		"clientId":               cfg.Exchange,
		"tokenEndpoint":          endpoint,
		"scopes":                 scopes,
		"targetPrivacyZoneScope": zone,
	}
	if strict {
		old := maps.Clone(obj(pu["token"]))
		if old["allowedAud"] == requester["clientId"] {
			old["allowedAud"] = cfg.Exchange
		}
		existing := maps.Clone(obj(cu["tokenExchange"]))
		if existing == nil {
			return nil, bad("Missing token exchange")
		}
		if has(existing, "audience") {
			if strings.TrimSpace(str(existing["audience"])) == "" {
				return nil, bad("Invalid audience")
			}
			exchange["audience"] = existing["audience"]
		}
		existing["scopes"] = scopes
		if !same(old, pt) || !same(cu["token"], ct) || !same(cu["acl"], M{}) || !same(existing, exchange) {
			return nil, bad("Conflicting managed security configuration")
		}
	}
	cu["token"] = ct
	cu["acl"] = M{}
	cu["tokenExchange"] = exchange
	pu["token"] = pt
	return scopes, nil
}

func (s *Server) authorize(ctx context.Context, m, svc M, a string) error {
	version, env := str(m["policyVersion"]), str(m["environment"])
	if svc["environment"] != env || policies[version] == nil {
		return bad("Invalid policy or environment")
	}
	req := obj(m["requesterDetails"])
	details := obj(req["service"])
	globals := M{"environment": s.Envs[env]}
	if version == r1 {
		if _, ok := req["scopes"].([]any); !ok {
			return bad("Requester scopes are required")
		}
		scopes, err := s.secure(ctx, m, svc, details, true)
		if err != nil {
			return err
		}
		globals["managedApplicationScopes"] = scopes
	}
	input := maps.Clone(m)
	delete(input, "operationId")
	delete(input, "lifecycleAction")
	input["globals"] = globals
	input["action"] = a
	combined := append([]any{}, arr(req["scopes"])...)
	if zone := str(details["privacyZone"]); zone != "" {
		combined = append(combined, zone)
	}
	input["combinedScopes"] = combined
	raw, err := json.Marshal(input)
	var record cedar.Record
	if err != nil || json.Unmarshal(raw, &record) != nil {
		return bad("Invalid Cedar context")
	}
	decision, diag := cedar.Authorize(
		policies[version],
		cedar.EntityMap{},
		cedar.Request{
			Principal: cedar.NewEntityUID("SDX::User", "system"),
			Action:    cedar.NewEntityUID("SDX::Action", "SubmitConnectionRequest"),
			Resource: cedar.NewEntityUID(
				"SDX::ConnectionRequest",
				cedar.String(str(m["clientId"])+":"+str(m["serviceId"])),
			),
			Context: record,
		},
	)
	if decision != cedar.Allow || len(diag.Errors) > 0 {
		return bad("Connection request change not allowed by " + version + " policy")
	}
	return nil
}
