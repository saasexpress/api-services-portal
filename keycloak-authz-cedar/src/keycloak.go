package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type identity struct {
	Active bool
	Typ    string
	Sub    string
	Client string `json:"client_id"`
	Iss    string
	Exp    int64
}

var upstream = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func bearer(r *http.Request) string {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
		return parts[1]
	}
	return ""
}

func (s *server) keycloak(ctx context.Context, path string, form url.Values, token string, out any) bool {
	method := "GET"
	if form != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, path, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	if form != nil {
		req.SetBasicAuth(s.client, s.secret)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := upstream.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(out) == nil
}

func (s *server) authenticate(ctx context.Context, token string) (identity, result) {
	var who identity
	if token == "" {
		return who, unauthorized
	}
	if !s.keycloak(ctx, s.issuer+"/protocol/openid-connect/token/introspect", url.Values{"token": {token}}, "", &who) {
		return who, unavailable
	}
	if !who.Active || who.Typ != "Bearer" || who.Client == "" || who.Iss != s.issuer || who.Sub == "" || who.Exp <= time.Now().Unix() {
		return who, unauthorized
	}
	return who, ok(nil)
}

func (s *server) groups(ctx context.Context, sub string) ([]string, bool) {
	var login struct {
		Access string `json:"access_token"`
	}
	if !s.keycloak(ctx, s.issuer+"/protocol/openid-connect/token", url.Values{"grant_type": {"client_credentials"}}, "", &login) || login.Access == "" {
		return nil, false
	}
	var ids []string
	var groups []ref
	if !s.keycloak(ctx, s.admin+"/users/"+url.PathEscape(sub)+"/groups?max=-1", nil, login.Access, &groups) {
		return nil, false
	}
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return ids, true
}
