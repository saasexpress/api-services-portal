// Package data owns the provisioner's upstream HTTP and OAuth clients.
package data

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type Environment struct {
	Public   string   `json:"public_url"`
	Kong     string   `json:"kong_admin_url"`
	Override string   `json:"client_runtime_override"`
	Exchange string   `json:"sdx_token_exchange_client_id"`
	Endpoint string   `json:"sdx_token_exchange_token_url"`
	Issuers  []string `json:"sdx_trusted_issuers,omitempty"`
	ClientID string   `json:"client_id"`
	Token    string   `json:"oauth_token_url"`
	Gateway  string   `json:"gwa_api_url"`
	Edge     string   `json:"operator_edge_url"`
	CA       string   `json:"ca_token_url"`
}

type Client struct {
	Base, Prefix, TokenURL, ID string
	mu                         sync.Mutex
	token                      string
	until                      time.Time
}

type Clients struct {
	SDX, APS, CSS, Feed *Client
	Gateway             map[string]*Client
	Envs                map[string]Environment
}

func New() (*Clients, error) {
	envs := map[string]Environment{}
	if path := os.Getenv("ENVIRONMENTS_CONFIG_FILE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &envs) != nil || envs == nil {
			return nil, errors.New("invalid environment configuration")
		}
	}
	client := func(prefix string) *Client {
		return &Client{
			Base:     os.Getenv(prefix + "_BASE_URL"),
			Prefix:   prefix,
			TokenURL: os.Getenv(prefix + "_TOKEN_URL"),
			ID:       os.Getenv(prefix + "_CLIENT_ID"),
		}
	}
	c := &Clients{
		SDX:     client("SDX"),
		APS:     client("APS"),
		CSS:     client("CSS"),
		Feed:    &Client{Base: os.Getenv("FEED_URL")},
		Gateway: map[string]*Client{},
		Envs:    envs,
	}
	for name, e := range envs {
		if e.Token == "" || e.Kong == "" {
			return nil, errors.New("missing oauth_token_url or kong_admin_url for " + name)
		}
		g := client("GWA")
		g.Base = e.Gateway
		g.TokenURL = e.Token
		if e.ClientID != "" {
			g.ID = e.ClientID
		}
		c.Gateway[name] = g
	}
	return c, nil
}

var transport = &http.Client{
	Timeout:       45 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c *Client) access(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.until) {
		return c.token, nil
	}
	u, err := url.Parse(c.TokenURL)
	insecure := os.Getenv("OAUTH_ALLOW_INSECURE_REQUESTS") == "true" && os.Getenv("NODE_ENV") != "production"
	if err != nil || u.Host == "" || u.Scheme != "https" && !(u.Scheme == "http" && insecure) || c.ID == "" {
		return "", errors.New("invalid OAuth configuration")
	}
	env := func(name string) string { return os.Getenv(c.Prefix + "_" + name) }
	raw, err := os.ReadFile(env("JWK_PATH"))
	if err != nil {
		return "", err
	}
	var key jose.JSONWebKey
	if json.Unmarshal(raw, &key) != nil || !key.Valid() || key.IsPublic() {
		return "", errors.New("private JWK required")
	}
	alg := env("KEY_ALG")
	if alg == "" {
		alg = key.Algorithm
	}
	if alg == "" {
		alg = "RS256"
	}
	if strings.HasPrefix(alg, "HS") {
		return "", errors.New("asymmetric JWK required")
	}
	kid := env("KID")
	if kid == "" {
		kid = key.KeyID
	}
	opts := new(jose.SignerOptions).WithType("JWT")
	if kid != "" {
		opts.WithHeader("kid", kid)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.SignatureAlgorithm(alg), Key: key.Key}, opts)
	if err != nil {
		return "", err
	}
	now := time.Now()
	assertion, err := jwt.Signed(signer).
		Claims(jwt.Claims{Issuer: c.ID, Subject: c.ID, Audience: jwt.Audience{c.TokenURL}, IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(time.Minute)), ID: rand.Text()}).
		Serialize()
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_id":             {c.ID},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
		"client_assertion":      {assertion},
	}
	for _, k := range []string{"scope", "audience"} {
		if v := env(strings.ToUpper(k)); v != "" {
			form.Set(k, v)
		}
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access  string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err = send(req, &token); err != nil {
		return "", err
	}
	if token.Access == "" {
		return "", errors.New("missing access token")
	}
	c.token = token.Access
	c.until = now.Add(time.Duration(token.Expires-30) * time.Second)
	return c.token, nil
}

type Status int

func (s Status) Error() string { return fmt.Sprintf("upstream returned %d", s) }
func send(req *http.Request, out any) error {
	res, err := transport.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return Status(res.StatusCode)
	}
	if out == nil || res.StatusCode == 204 {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var b bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&b).Encode(in); err != nil {
			return err
		}
	}
	return c.Request(ctx, method, path, "application/json", &b, out)
}

func (c *Client) Request(ctx context.Context, method, path, contentType string, body io.Reader, out any) error {
	if c == nil || c.Base == "" {
		return errors.New("upstream is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+"/"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	if c.Prefix != "" {
		token, err := c.access(ctx)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return send(req, out)
}
