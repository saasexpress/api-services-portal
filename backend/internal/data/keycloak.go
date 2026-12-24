package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Keycloak struct{ Issuer, AuthzIssuer, Client, Secret, Gateway, Kong string }

// Authorization can use Cedar while identity, group and client management stay on Keycloak.
func (k Keycloak) authorizationIssuer() string {
	if k.AuthzIssuer != "" {
		return k.AuthzIssuer
	}
	return k.Issuer
}

func (k Keycloak) authorizationAdmin() string {
	return strings.Replace(k.authorizationIssuer(), "/realms/", "/admin/realms/", 1)
}

type Permission struct {
	ID     string `json:"rsid"`
	Name   string `json:"rsname"`
	Scopes []string
}

type ResourceScope struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Resource struct {
	ID                      string `json:"_id"`
	Name, DisplayName, Type string
	Scopes                  []ResourceScope `json:"resource_scopes"`
}

type Group struct {
	ID         string              `json:"id,omitempty"`
	Name       string              `json:"name"`
	Attributes map[string][]string `json:"attributes"`
}

type Status int

func (s Status) Error() string { return fmt.Sprintf("upstream status %d", s) }

var client = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func call(ctx context.Context, method, endpoint, token string, body, out any) error {
	return callWithAuth(ctx, method, endpoint, token, body, out, nil)
}

func callWithAuth(ctx context.Context, method, endpoint, token string, body, out any, basic *Keycloak) error {
	var reader io.Reader
	mime := "application/json"
	if form, ok := body.(url.Values); ok {
		reader = strings.NewReader(form.Encode())
		mime = "application/x-www-form-urlencoded"
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(b))
	}
	r, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", mime)
	r.Header.Set("Accept", "application/json")
	if basic != nil {
		r.SetBasicAuth(basic.Client, basic.Secret)
	} else if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return Status(res.StatusCode)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (k Keycloak) Login(ctx context.Context) (string, error) {
	var res struct {
		Token string `json:"access_token"`
	}
	err := call(ctx, "POST", k.Issuer+"/protocol/openid-connect/token", "", url.Values{"grant_type": {"client_credentials"}, "client_id": {k.Client}, "client_secret": {k.Secret}}, &res)
	if err == nil && res.Token == "" {
		err = errors.New("empty service credential")
	}
	return res.Token, err
}

func (k Keycloak) Permissions(ctx context.Context, pat, subject string, scopes []string) ([]Permission, error) {
	var ticket struct{ Ticket string }
	err := call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/permission", pat, []any{map[string]any{"resource_scopes": scopes}}, &ticket)
	if err != nil {
		return nil, err
	}
	var list []Permission
	err = call(ctx, "POST", k.authorizationIssuer()+"/protocol/openid-connect/token", subject, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:uma-ticket"}, "ticket": {ticket.Ticket}, "submit_request": {"false"}, "response_mode": {"permissions"}}, &list)
	if err == Status(403) {
		return []Permission{}, nil
	}
	return list, err
}

func (k Keycloak) Resource(ctx context.Context, pat, id string) (Resource, error) {
	var resource Resource
	err := call(ctx, "GET", k.authorizationIssuer()+"/authz/protection/resource_set/"+url.PathEscape(id), pat, nil, &resource)
	return resource, err
}

func (k Keycloak) Create(ctx context.Context, pat, name, display string, scopes []string) (Resource, error) {
	var resource Resource
	err := call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/resource_set", pat, map[string]any{"name": name, "displayName": display, "type": "namespace", "resource_scopes": scopes, "ownerManagedAccess": true}, &resource)
	return resource, err
}

func (k Keycloak) Grant(ctx context.Context, pat, id, sub, scope string) error {
	return call(ctx, "POST", k.authorizationIssuer()+"/authz/protection/permission/ticket", pat, map[string]any{"resource": id, "requester": sub, "granted": true, "scopeName": scope}, nil)
}

func (k Keycloak) Delete(ctx context.Context, pat, id string) error {
	if id == "" {
		return errors.New("missing resource id")
	}
	return call(ctx, "DELETE", k.authorizationIssuer()+"/authz/protection/resource_set/"+url.PathEscape(id), pat, nil, nil)
}

func (k Keycloak) admin() string { return strings.Replace(k.Issuer, "/realms/", "/admin/realms/", 1) }
func (k Keycloak) Group(ctx context.Context, pat, name string) (Group, error) {
	var g Group
	path := "/group-by-path/ns"
	if name != "" {
		path += "/" + url.PathEscape(name)
	}
	err := call(ctx, "GET", k.admin()+path, pat, nil, &g)
	return g, err
}

func (k Keycloak) AddGroup(ctx context.Context, pat, parent, name string) error {
	return call(ctx, "POST", k.admin()+"/groups/"+url.PathEscape(parent)+"/children", pat, Group{Name: name}, nil)
}

func (k Keycloak) Decommission(ctx context.Context, pat, subject string, g Group) error {
	if err := call(ctx, "DELETE", k.Gateway+"/v2/namespaces/"+url.PathEscape(g.Name), subject, nil, nil); err != nil {
		return err
	}
	if g.Attributes == nil {
		g.Attributes = map[string][]string{}
	}
	g.Attributes["decommissioned"] = []string{"true"}
	return call(ctx, "PUT", k.admin()+"/groups/"+url.PathEscape(g.ID), pat, g, nil)
}

func (s *Store) Activity(ctx context.Context, action, name, actor string) error {
	_, err := s.Exec(ctx, `insert into "Activity"(context,type,name,action,result,message,"refId",namespace,"filterKey1","filterKey2","createdAt_utc","updatedAt_utc") values(json_build_object('message','{actor} '||$2::text||'d {ns} namespace','params',json_build_object('actor',$4::text,'ns',$1::text))::text,'Namespace',$1,$2,'success',$3,$1,$1,'Namespace:'||$1,'actor:'||$4,now() at time zone 'UTC',now() at time zone 'UTC')`, name, action, strings.ToUpper(action[:1])+action[1:]+"d "+name+" namespace", actor)
	return err
}

func (k Keycloak) Access(ctx context.Context, subject, id string) ([]Permission, error) {
	var list []Permission
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:uma-ticket"}, "audience": {k.Client}, "permission": {id}, "response_mode": {"permissions"}, "submit_request": {"false"}}
	var basic *Keycloak
	if k.AuthzIssuer != "" {
		// Cedar authenticates the requesting service separately from the subject.
		basic = &k
		form.Set("subject_token", subject)
	}
	err := callWithAuth(ctx, "POST", k.authorizationIssuer()+"/protocol/openid-connect/token", subject, form, &list, basic)
	if err == Status(403) {
		return nil, nil
	}
	return list, err
}

// Rename preserves UMA scope, owner and attribute metadata during the full PUT.
func (k Keycloak) Rename(ctx context.Context, pat, id, ns, display string) error {
	if id == "" {
		return errors.New("missing resource id")
	}
	endpoint := k.authorizationIssuer() + "/authz/protection/resource_set/" + url.PathEscape(id)
	var resource map[string]any
	if err := call(ctx, "GET", endpoint, pat, nil, &resource); err != nil {
		return err
	}
	if resource["name"] != ns || resource["type"] != "namespace" {
		return errors.New("unexpected namespace resource")
	}
	if k.AuthzIssuer != "" {
		// The protection API reads scope references but replaces scopes by name.
		refs, ok := resource["resource_scopes"].([]any)
		if !ok {
			return ErrRequest
		}
		names := make([]string, 0, len(refs))
		for _, ref := range refs {
			scope, _ := ref.(map[string]any)
			name, _ := scope["name"].(string)
			if name == "" {
				return ErrRequest
			}
			names = append(names, name)
		}
		delete(resource, "resource_scopes")
		resource["scopes"] = names
	}
	resource["displayName"] = display
	return call(ctx, "PUT", endpoint, pat, resource, nil)
}
