package controllers

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
)

func memberName(sub M) string {
	return strings.ToLower(field(sub, "member", "memberClass") + "." + field(sub, "member", "memberId"))
}

func (s *Server) plugins(side string, tags []any, up, owner, rg M, service, clientHost string) ([]M, error) {
	env := str(rg["environment"])
	set := "sdx.edge." + str(rg["name"]) + "." + env
	public := strings.TrimRight(s.Envs[env].Public, "/")
	prefix := public + "/keysets/"
	const location = "/etc/secrets/sdx-edge-signing-cert/tls.key"
	direction, verify := "response", "request"
	acl := service
	order := []string{"mtlsAuth", "mtlsAcl", "acl", "sign", "verify", "token", "counterSign", "tokenExchange"}
	if side == "c" {
		direction, verify = "request", "response"
		acl = str(owner["clientId"])
		order = []string{"dpop", "token", "acl", "sign", "verify", "counterSign", "tokenExchange"}
	}
	if side == "service" {
		order = []string{"mtlsAuth", "mtlsAcl", "acl", "sign", "verify", "token", "counter_sign"}
	}
	result := []M{}
	for _, k := range order {
		if !has(up, k) {
			continue
		}
		x := obj(up[k])
		var cfg M
		name := k
		switch k {
		case "dpop":
			cfg = M{}
		case "mtlsAuth":
			name = "mtls-auth"
			cfg = M{
				"upstream_cert_fingerprint_header": "X-Client-Cert-Fingerprint",
				"upstream_cert_serial_header":      "X-Client-Cert-Serial",
				"upstream_cert_i_dn_header":        "X-Client-Cert-I-DN",
				"upstream_cert_s_dn_header":        "X-Client-Cert-S-DN",
				"upstream_cert_cn_header":          "X-Client-Cert-CN",
			}
		case "mtlsAcl":
			name = "mtls-acl"
			cfg = M{"certificate_attribute": "common_name", "allow": []string{clientHost}}
			if side == "service" {
				attrs := map[string]string{
					"x-client-cert":             "cert",
					"x-client-cert-fingerprint": "fingerprint",
					"x-client-cert-serial":      "serial",
					"x-client-cert-i-dn":        "issuer_dn",
					"x-client-cert-s-dn":        "subject_dn",
					"x-client-cert-cn":          "common_name",
					"x-client-cert-org":         "organization",
				}
				attr := fallback(
					str(x["certificateAttribute"]),
					attrs[strings.ToLower(fallback(str(x["certificateHeaderName"]), "x-client-cert-i-dn"))],
				)
				if !slices.Contains(slices.Collect(maps.Values(attrs)), attr) {
					return nil, invalid("Invalid certificate attribute")
				}
				cfg = M{"certificate_attribute": attr, "allow": append([]any{}, arr(x["allow"])...)}
			}
		case "acl":
			cfg = M{"allow": []string{acl}}
		case "sign":
			if public == "" {
				return nil, problem{500, "Missing public URL"}
			}
			name = "trust-sign"
			cfg = M{
				"direction":            direction,
				"signature_header_key": "X-Edge-Token",
				"keyset_name":          set,
				"private_key_location": location,
				"alg":                  fallback(str(x["alg"]), "ES256"),
				"jwks_uri":             prefix + set + "/.well-known/jwks.json",
				"hash_alg":             "sha256",
			}
		case "verify":
			name = "trust-verify-signature"
			cfg = M{
				"direction":            verify,
				"signature_header_key": "X-Edge-Token",
				"manifest_type":        "signature-only",
				"iss_key_grace_period": 300,
			}
			if side != "service" {
				if public == "" {
					return nil, problem{500, "Missing public URL"}
				}
				cfg["allowed_jwks_uri_prefix"] = []string{prefix}
			}
		case "token":
			name = "jwt-keycloak"
			cfg = M{
				"consumer_match":                  x["consumerMatch"] == true,
				"consumer_match_claim":            fallback(str(x["consumerMatchClaim"]), "azp"),
				"consumer_match_claim_custom_id":  x["consumerMatchClaimCustomId"] == true,
				"consumer_match_ignore_not_found": x["consumerMatchIgnoreNotFound"] == true,
			}
			if side != "service" {
				cfg["uri_param_names"] = []string{}
			}
			if has(x, "allowedIss") {
				cfg["allowed_iss"] = x["allowedIss"]
			}
			if has(x, "allowedAud") {
				cfg["allowed_aud"] = x["allowedAud"]
			}
			if has(x, "scope") {
				cfg["scope"] = x["scope"]
				if side == "p" {
					cfg["scope"] = []any{x["scope"]}
				}
			}
		case "counterSign", "counter_sign":
			name = "trust-kms"
			cfg = M{"direction": direction, "operation": "sign", "signature_header_key": "X-Edge-Token"}
			if side == "service" {
				cfg["key_id"] = "urn:ca:bc:sdx:org:" + memberName(owner)
			} else {
				cfg["backend"] = "local"
				cfg["signature_algorithm"] = fallback(str(x["signatureAlgorithm"]), "ECDSA_SHA_512")
				cfg["keyset_name"] = "sdx.org." + memberName(owner) + "." + env
			}
		case "tokenExchange":
			name = "token-exchange"
			cfg = M{
				"scope_source":         "verified_subject_token",
				"keyset_name":          set,
				"private_key_location": location,
				"algorithm":            "ES256",
				"expiration":           60,
			}
			for from, to := range map[string]string{"clientId": "client_id", "tokenEndpoint": "token_endpoint", "scopes": "scopes", "audience": "audience", "targetPrivacyZoneScope": "target_privacy_zone_scope"} {
				if has(x, from) {
					cfg[to] = x[from]
				}
			}
		}
		result = append(result, plugin(name, tags, cfg))
	}
	return result, nil
}

func (s *Server) runtimePattern(ctx context.Context, p M) (resourceSet, error) {
	var set resourceSet
	env, name := str(p["environment"]), str(p["runtimeGroupName"])
	rg, err := s.owned(ctx, str(p["organization"]), name, env)
	if err != nil {
		return set, err
	}
	gw := str(rg["gatewayId"])
	host := str(rg["host"])
	edge, e := url.Parse(s.Envs[env].Edge)
	client, c := url.Parse(str(rg["consumerEndpoint"]))
	if e != nil || c != nil || edge.Hostname() == "" || client.Hostname() == "" || gw == "" || host == "" {
		return set, invalid("Incomplete runtime group configuration")
	}
	tags := []any{"ns." + gw + ".rg-" + name + "-" + env, "sdx"}
	base := "sdx.rg." + name + "." + env + "."
	internal := []string{"internal." + host, client.Hostname()}
	external := []string{host}
	methods := []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}
	route := func(suffix string, hosts, paths, verbs, protocols []string) M {
		return M{
			"name":      base + suffix,
			"tags":      tags,
			"hosts":     hosts,
			"paths":     paths,
			"methods":   verbs,
			"protocols": protocols,
		}
	}
	add := func(suffix string, routes []M, plug string, cfg M) M {
		doc := M{
			"kind":    "GatewayService",
			"name":    base + suffix,
			"tags":    tags,
			"url":     "https://10.0.0.1",
			"routes":  routes,
			"plugins": []M{plugin(plug, tags, cfg)},
		}
		if suffix != "DENY" {
			doc["tls_verify"] = false
		}
		set.Documents = append(set.Documents, doc)
		return doc
	}
	set.Gateway = gw
	deny := route("DENY", external, []string{"/"}, methods, []string{"https"})
	deny["snis"] = external
	add(
		"DENY",
		[]M{deny, route("DENY-INT", internal, []string{"/"}, methods, []string{"http"})},
		"request-termination",
		M{"status_code": 401, "message": "Access Denied. Route not found."},
	)
	message, _ := json.Marshal(
		M{"message": "hello from the internal endpoint of a CSBC Edge Server", "runtimeGroup": name},
	)
	add(
		"HELLO",
		[]M{route("HELLO", internal, []string{"/hello"}, []string{"GET"}, []string{"http"})},
		"request-termination",
		M{"status_code": 200, "content_type": "application/json", "body": string(message)},
	)
	add(
		"JWKS",
		[]M{
			route(
				"JWKS",
				[]string{client.Hostname()},
				[]string{"/.well-known/jwks.json", "~/keysets/(?<key_set>.+)/.well-known/jwks.json"},
				[]string{"GET"},
				[]string{"http", "https"},
			),
		},
		"trust-registry",
		M{},
	)
	kms := route("KMS", external, []string{"/csr"}, []string{"POST"}, []string{"https", "http"})
	kms["snis"] = external
	kms["headers"] = M{"X-Client-Id": []string{"SDX-OPERATOR"}}
	add("KMS", []M{kms}, "trust-kms", M{"operation": "create_key"})
	base = "ops.c." + base
	op := route(
		"KMS",
		[]string{edge.Hostname()},
		[]string{"/edge/" + name + "/csr"},
		[]string{"POST"},
		[]string{"https", "http"},
	)
	op["strip_path"] = true
	doc := add(
		"KMS",
		[]M{op},
		"request-transformer",
		M{
			"add":     M{"headers": []string{"X-Client-Id:SDX-OPERATOR"}},
			"replace": M{"headers": []string{"Host:" + host}},
		},
	)
	doc["tls_verify"] = true
	doc["url"] = str(rg["sdxEndpoint"]) + "/csr"
	return set, nil
}
