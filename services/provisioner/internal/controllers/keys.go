package controllers

import (
	"bytes"
	"context"
	"crypto"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-jose/go-jose/v4"
)

type keyMaterial struct {
	name, kid, public string
	jwk               jose.JSONWebKey
}

func (k keyMaterial) ref() M { return M{"name": k.name, "kid": k.kid} }
func (k keyMaterial) equal(other keyMaterial) bool {
	a, e := k.jwk.Thumbprint(crypto.SHA256)
	b, f := other.jwk.Thumbprint(crypto.SHA256)
	return e == nil && f == nil && bytes.Equal(a, b)
}

func readKey(v M) (keyMaterial, error) {
	k := keyMaterial{name: str(v["name"]), kid: clean(v["kid"]), public: str(obj(v["pem"])["public_key"])}
	if k.public != "" {
		block, rest := pem.Decode([]byte(k.public))
		if block == nil || len(bytes.TrimSpace(rest)) != 0 {
			return k, invalid("Invalid public key PEM")
		}
		var err error
		switch block.Type {
		case "PUBLIC KEY":
			k.jwk.Key, err = x509.ParsePKIXPublicKey(block.Bytes)
		case "RSA PUBLIC KEY":
			k.jwk.Key, err = x509.ParsePKCS1PublicKey(block.Bytes)
		default:
			return k, invalid("Expected a public key")
		}
		if err != nil {
			return k, invalid("Invalid public key")
		}
	} else {
		raw, err := json.Marshal(parse(v["jwk"]))
		if err != nil || json.Unmarshal(raw, &k.jwk) != nil {
			return k, invalid("Invalid JWK")
		}
	}
	if !k.jwk.Valid() || !k.jwk.IsPublic() {
		return k, invalid("Expected public key material")
	}
	return k, nil
}

func certificate(input, ca string) (keyMaterial, error) {
	var k keyMaterial
	var chain []*x509.Certificate
	for _, part := range []string{input, ca} {
		rest := []byte(part)
		for len(bytes.TrimSpace(rest)) > 0 {
			var block *pem.Block
			block, rest = pem.Decode(rest)
			if block == nil || block.Type != "CERTIFICATE" {
				return k, invalid("Invalid certificate PEM")
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return k, invalid("Invalid certificate")
			}
			chain = append(chain, cert)
		}
	}
	if len(chain) == 0 || strings.TrimSpace(input) == "" {
		return k, invalid("Missing certificate")
	}
	k.jwk.Key = chain[0].PublicKey
	k.public = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: chain[0].RawSubjectPublicKeyInfo}))
	if ca != "" {
		for i, cert := range chain {
			issuer := chain[min(i+1, len(chain)-1)]
			if !bytes.Equal(cert.RawIssuer, issuer.RawSubject) ||
				issuer.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
				return k, invalid("Certificate chain verification failed")
			}
		}
		k.jwk.Certificates = chain
	}
	if !k.jwk.Valid() || !k.jwk.IsPublic() {
		return k, invalid("Unsupported certificate key")
	}
	return k, nil
}

func (s *Server) checkSigning(ctx context.Context, sub M, env string) error {
	member := memberName(sub)
	gw := "sdx-o-" + strings.ReplaceAll(member, ".", "-")
	var keys M
	if err := s.Gateway[env].Do(ctx, "GET", "namespaces/"+esc(gw)+"/keys?key_set="+url.QueryEscape("sdx.org."+member+"."+env), nil, &keys); err != nil {
		return err
	}
	rows := arr(keys["keys"])
	for _, v := range arr(keys["key_sets"]) {
		rows = append(rows, arr(obj(v)["keys"])...)
	}
	for _, row := range rows {
		if k, err := readKey(obj(row)); err == nil && k.kid != "" {
			return nil
		}
	}
	return bad("Counter-sign requires a published organization signing key")
}

func (s *Server) keyPattern(ctx context.Context, p M, action string) (resourceSet, error) {
	var set resourceSet
	env, org, rg, client, op := str(
		p["environment"],
	), str(
		p["organization"],
	), str(
		p["runtimeGroupName"],
	), str(
		p["clientId"],
	), str(
		p["operation"],
	)
	if op != "" && (!slices.Contains([]string{"add", "rotate", "replace", "delete"}, op) || action == "delete") {
		return set, invalid("Invalid key operation or action")
	}
	var id, typ, category, value string
	switch {
	case rg != "":
		group, err := s.owned(ctx, org, rg, env)
		if err != nil {
			return set, err
		}
		set.Gateway = str(group["gatewayId"])
		id, typ, category, value = rg, "runtime-group", "edge", rg
		if op == "" && action != "delete" {
			op = "add"
		}
	case client != "":
		sub, err := s.get(ctx, "catalog/subsystems/"+esc(client))
		if err != nil {
			return set, err
		}
		detail, err := s.client(ctx, sub)
		if err != nil {
			return set, err
		}
		set.Gateway = field(detail, "gateway", "id")
		id, typ, category, value = strings.ToLower(client), "client", "sys", client
	default:
		orgs, err := s.rows(ctx, "catalog/organizations")
		if err != nil {
			return set, err
		}
		for _, o := range orgs {
			if o["name"] == org && field(o, "member", "memberId") != "" &&
				field(o, "member", "memberClass") != "" {
				id = memberName(o)
				set.Gateway = "sdx-o-" + strings.ReplaceAll(id, ".", "-")
				break
			}
		}
		typ, category, value = "organization", "org", org
	}
	if set.Gateway == "" {
		return set, invalid("Missing key gateway")
	}
	keyset := "sdx." + category + "." + id + "." + env
	base := "urn:ca:bc:sdx:" + category + ":" + id + ":" + env
	name := "sdx.keys." + id + "." + env + "." + category
	if category == "org" {
		name = "sdx.keys." + id + ".org." + env
	}
	tag := "ns." + set.Gateway + ".key-" + id + "-" + env
	edge := canonical(s.Envs[env].Edge)
	if edge == "" {
		return set, problem{500, "Missing edge URL"}
	}
	info := M{"type": typ, "set": keyset, "endpoint": edge + "/keysets/" + keyset + "/.well-known/jwks.json"}
	set.Documents = []M{
		{"kind": "Information", "data": info},
		{"kind": "GatewayKeySet", "name": keyset, "tags": []any{tag}},
	}
	if action == "delete" {
		return set, nil
	}
	var incoming []keyMaterial
	for _, cert := range arr(p["certificatePem"]) {
		k, err := certificate(str(cert), str(p["caCerts"]))
		if err != nil {
			return set, err
		}
		incoming = append(incoming, k)
	}
	if len(incoming) == 0 && str(p["publicKeyPem"]) != "" {
		k, err := readKey(M{"pem": M{"public_key": p["publicKeyPem"]}})
		if err != nil {
			return set, err
		}
		incoming = append(incoming, k)
	}
	if len(incoming) == 0 && op != "delete" || op != "" && len(incoming) > 1 {
		return set, invalid("Expected one public key or certificate")
	}
	var desired []keyMaterial
	if op == "" {
		for i, k := range incoming {
			suffix := ":" + strconv.Itoa(i)
			k.name = name + suffix
			k.kid = base + suffix
			desired = append(desired, k)
		}
	} else {
		var current M
		q := url.Values{"tag": {tag}, "key_set": {keyset}}
		if err := s.Gateway[env].Do(ctx, "GET", "namespaces/"+esc(set.Gateway)+"/keys?"+q.Encode(), nil, &current); err != nil {
			return set, err
		}
		if arr(current["keys"]) == nil {
			return set, invalid("Incomplete current key set")
		}
		var existing []keyMaterial
		for _, v := range arr(current["keys"]) {
			k, err := readKey(obj(v))
			if err != nil || k.name == "" || k.kid == "" {
				return set, invalid("Unusable existing key")
			}
			existing = append(existing, k)
		}
		var err error
		desired, set.Changes, err = changeKeys(existing, incoming, op, str(p["targetKid"]), str(p["kid"]), base, name)
		if err != nil {
			return set, err
		}
		info["changes"] = set.Changes
		set.Delete = "apply"
	}
	for _, k := range desired {
		doc := M{
			"kind": "GatewayKey",
			"name": k.name,
			"kid":  k.kid,
			"set":  M{"name": keyset},
			"tags": []any{tag, "type:" + typ, "name:" + value + "." + env},
		}
		if len(k.jwk.Certificates) > 0 || k.public == "" {
			k.jwk.KeyID = k.kid
			raw, err := json.Marshal(k.jwk)
			if err != nil {
				return set, err
			}
			doc["jwk"] = string(raw)
		} else {
			doc["pem"] = M{"public_key": k.public}
		}
		set.Documents = append(set.Documents, doc)
	}
	return set, nil
}

// changeKeys computes a complete desired set before issuing any gateway write.
// Duplicate adds are idempotent. Rotation requires fresh public material.
func changeKeys(existing, incoming []keyMaterial, op, target, kid, base, name string) ([]keyMaterial, M, error) {
	added, removed, retained := []M{}, []M{}, []M{}
	var desired []keyMaterial
	targeted := op == "replace" || op == "delete"
	found, duplicate := false, false
	for _, k := range existing {
		match := op != "delete" && k.equal(incoming[0])
		if match {
			duplicate = true
		}
		if targeted && k.kid == target {
			found = true
			if !match {
				removed = append(removed, k.ref())
				continue
			}
		}
		desired = append(desired, k)
		retained = append(retained, k.ref())
	}
	if targeted && !found {
		return nil, nil, invalid("Target key not found")
	}
	if op == "delete" && len(desired) == 0 {
		return nil, nil, invalid("Cannot remove the final key with a targeted delete")
	}
	if op == "rotate" && duplicate {
		return nil, nil, invalid("Rotation requires new key material")
	}
	if op != "delete" && !duplicate {
		k := incoming[0]
		suffix := fallback(kid, uuid()[:8])
		k.kid = base + ":" + suffix
		if strings.HasPrefix(kid, "urn:") {
			k.kid = kid
			suffix = kid[strings.LastIndex(kid, ":")+1:]
		}
		k.name = name + ":" + suffix
		for _, old := range desired {
			if k.kid == old.kid || k.name == old.name {
				return nil, nil, invalid("Duplicate key identifier")
			}
		}
		desired = append(desired, k)
		added = append(added, k.ref())
	}
	return desired, M{"operation": op, "added": added, "removed": removed, "retained": retained}, nil
}
