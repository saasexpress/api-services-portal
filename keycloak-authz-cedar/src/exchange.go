package main

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type request struct {
	ID     string   `json:"resource_id"`
	Scopes []string `json:"resource_scopes"`
}

func (s *server) ticket(r *http.Request) result {
	var items []request
	if !decode(r, &items) || len(items) == 0 {
		return invalid
	}
	for _, q := range items {
		if q.ID == "" && len(q.Scopes) == 0 {
			return invalid
		}
	}
	ticket := id()
	_, err := s.db.Exec(r.Context(), `WITH expired AS (DELETE FROM uma_ticket WHERE expires<=now())
 INSERT INTO uma_ticket VALUES($1,$2,now()+interval '60 seconds',$3)`, ticket, s.tenant(), items)
	if err != nil {
		return dbError(err)
	}
	return created(map[string]string{"ticket": ticket})
}

func (s *server) exchange(r *http.Request) result {
	if r.ParseForm() != nil {
		return invalid
	}
	f := r.PostForm
	// The Gateway Admin API has a single resourceAuthServer URL for its
	// protection token and UMA decisions. Keycloak still issues the token.
	if f.Get("grant_type") == "client_credentials" {
		if f.Get("client_id") != s.client || subtle.ConstantTimeCompare([]byte(f.Get("client_secret")), []byte(s.secret)) != 1 {
			return failure(401, "invalid_client")
		}
		var session map[string]any
		if !s.keycloak(r.Context(), s.issuer+"/protocol/openid-connect/token", url.Values{"grant_type": {"client_credentials"}}, "", &session) {
			return unavailable
		}
		return ok(session)
	}
	if f.Get("grant_type") != "urn:ietf:params:oauth:grant-type:uma-ticket" {
		return failure(400, "unsupported_grant_type")
	}
	ctx := r.Context()
	token := bearer(r)
	ticket := f.Get("ticket")
	decision := f.Get("response_mode") == "decision"
	if decision {
		if ticket != "" || f.Get("audience") != s.client || len(f["permission"]) != 1 || !strings.Contains(f.Get("permission"), "#") {
			return invalid
		}
	} else if ticket == "" {
		client, secret, ok := r.BasicAuth()
		if !ok || client != s.client || subtle.ConstantTimeCompare([]byte(secret), []byte(s.secret)) != 1 {
			return failure(401, "invalid_client")
		}
		if f.Get("audience") != s.client || len(f["permission"]) != 1 || f.Get("permission") == "" || (f.Get("response_mode") != "" && f.Get("response_mode") != "permissions") {
			return invalid
		}
		token = f.Get("subject_token")
	} else if f.Get("response_mode") != "permissions" || len(ticket) != 36 {
		return invalid
	}
	who, res := s.authenticate(ctx, token)
	if res.status != 200 {
		return res
	}
	var st state
	if err := s.load(ctx, &st); err != nil {
		return dbError(err)
	}
	var items []request
	if ticket != "" {
		err := s.db.QueryRow(ctx, "DELETE FROM uma_ticket WHERE id::text=$1 AND tenant=$2 AND expires>now() RETURNING requests", ticket, s.tenant()).Scan(&items)
		if err != nil {
			return dbError(err)
		}
	} else {
		name, sc, scoped := strings.Cut(f.Get("permission"), "#")
		if name == "" || scoped && sc == "" {
			return invalid
		}
		for _, v := range st.Resources {
			if v.Name == name || v.ID == name {
				q := request{ID: v.ID}
				if sc != "" {
					q.Scopes = []string{sc}
				}
				items = append(items, q)
			}
		}
		if len(items) != 1 {
			return denied
		}
	}
	var groups []string
	if slices.ContainsFunc(st.Policies, func(p policy) bool { return p.Type == "group" }) {
		var ok bool
		groups, ok = s.groups(ctx, who.Sub)
		if !ok {
			return unavailable
		}
	}
	perms := st.evaluate(who, groups, items)
	if len(perms) == 0 {
		return denied
	}
	if decision {
		return ok(map[string]bool{"result": true})
	}
	if ticket != "" || f.Get("response_mode") == "permissions" {
		return ok(perms)
	}
	now := time.Now().Unix()
	exp := min(now+60, who.Exp)
	rpt := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "keycloak-authz-cedar", "sub": who.Sub, "aud": s.client, "iat": now, "exp": exp, "jti": id(),
		"authorization": map[string]any{"permissions": perms},
	})
	signed, err := rpt.SignedString([]byte(s.signingKey))
	if err != nil {
		return unavailable
	}
	return ok(map[string]any{"access_token": signed, "token_type": "Bearer", "expires_in": exp - now})
}
