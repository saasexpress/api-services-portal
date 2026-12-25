package controllers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func digest(value string) string {
	h := sha256.Sum256([]byte(value))
	return "portal:" + hex.EncodeToString(h[:])
}

// A domain cookie can coexist with a host-only cookie across sign-ins.
// Limit database lookups and require a matching verified subject for every candidate.
func sessionKeys(r *http.Request) []string {
	var keys []string
	for _, c := range r.CookiesNamed("keystone.sid") {
		if c.Value != "" {
			keys = append(keys, digest(c.Value))
		}
		if len(keys) == 4 {
			break
		}
	}
	return keys
}

func cookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: "keystone.sid", Value: value, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(os.Getenv("EXTERNAL_URL"), "https://"), SameSite: http.SameSiteLaxMode, MaxAge: age}
}

// Only an explicit bearer header can identify a CLI user. Forwarded
// access tokens must belong to the portal, just like browser sessions.
func (s Server) apiUser(r *http.Request) (data.Identity, error) {
	if s.Auth == nil {
		return data.Identity{}, errors.New("authentication unavailable")
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return s.Auth.VerifyAPIBearer(r.Context(), subjectToken(r))
	}
	return s.Auth.Verify(r.Context(), subjectToken(r))
}

func (s Server) user(r *http.Request) (data.Identity, bool) {
	u, key := s.session(r)
	return u, key != ""
}

func (s Server) session(r *http.Request) (data.Identity, string) {
	keys := sessionKeys(r)
	if len(keys) == 0 || s.Auth == nil {
		return data.Identity{}, ""
	}
	claims, err := s.Auth.Verify(r.Context(), r.Header.Get("X-Forwarded-Access-Token"))
	if err != nil {
		return data.Identity{}, ""
	}
	return s.matchSession(r, claims, keys)
}

func (s Server) matchSession(r *http.Request, claims data.Identity, keys []string) (data.Identity, string) {
	for _, key := range keys {
		u, err := s.Directory.Session(r.Context(), key, claims.Sub)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil || u.Sub != claims.Sub || u.Username != claims.Username {
			break
		}
		return u, key
	}
	return data.Identity{}, ""
}

func (s Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/session", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if len(sessionKeys(r)) == 0 {
			write(w, 200, map[string]bool{"anonymous": true, "maintenance": false})
			return
		}
		u, ok := s.user(r)
		if !ok {
			http.SetCookie(w, cookie("", -1))
			reason := "invalid_session"
			if r.Header.Get("X-Forwarded-Access-Token") == "" {
				reason = "proxy_session_expired"
			}
			write(w, 401, map[string]string{"error": reason})
			return
		}
		write(w, 200, map[string]any{"anonymous": false, "maintenance": false, "user": u})
	})
	mux.HandleFunc("GET /admin/signin", func(w http.ResponseWriter, r *http.Request) {
		if s.Auth == nil {
			unavailable(w, r)
			return
		}
		u, err := s.Auth.Verify(r.Context(), r.Header.Get("X-Forwarded-Access-Token"))
		if err != nil {
			http.Redirect(w, r, "/admin/signout", 302)
			return
		}
		if err = s.Gateways.MigrateIdentity(r.Context(), u); err != nil {
			failed(w)
			return
		}
		value := rand.Text()
		if err = s.Directory.Start(r.Context(), digest(value), u); err != nil {
			failed(w)
			return
		}
		http.SetCookie(w, cookie(value, 43200))
		to := r.URL.Query().Get("f")
		if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n\t") {
			to = "/"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, `<html><head><meta http-equiv="refresh" content="0;URL='%s'"></head></html>`, html.EscapeString(to))
	})
	mux.HandleFunc("GET /admin/signout", func(w http.ResponseWriter, r *http.Request) {
		for _, key := range sessionKeys(r) {
			if err := s.Directory.End(r.Context(), key); err != nil {
				failed(w)
				return
			}
		}
		http.SetCookie(w, cookie("", -1))
		params := url.Values{"post_logout_redirect_uri": {strings.TrimRight(os.Getenv("EXTERNAL_URL"), "/") + "/signout"}, "client_id": {os.Getenv("OIDC_CLIENT_ID")}}
		hint := r.Header.Get("X-Forwarded-Id-Token")
		if hint == "" {
			hint = r.Header.Get("X-Auth-Request-Id-Token")
		}
		if hint != "" {
			params.Set("id_token_hint", hint)
		}
		target := os.Getenv("OIDC_ISSUER") + "/protocol/openid-connect/logout?" + params.Encode()
		http.Redirect(w, r, "/oauth2/sign_out?rd="+url.QueryEscape(target), 302)
	})
}
