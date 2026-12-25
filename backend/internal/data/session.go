package data

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

type Identity struct {
	ID               string   `json:"id"`
	UserID           string   `json:"userId"`
	Sub              string   `json:"sub"`
	Username         string   `json:"username"`
	Name             string   `json:"name"`
	Email            string   `json:"email"`
	Provider         string   `json:"provider"`
	ProviderUsername string   `json:"providerUsername"`
	ProviderGUID     string   `json:"providerUserGuid"`
	Business         string   `json:"businessName"`
	Groups           []string `json:"groups"`
	Roles            []string `json:"roles"`
	Scopes           []string `json:"scopes"`
	Namespace        *string  `json:"namespace"`
}

func (s *Store) Start(ctx context.Context, key string, u Identity) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `insert into "User" (username,name,email,provider,"providerUsername","providerUserGuid","isAdmin")
 values($1,$2,nullif($3,''),$4,$5,$6,false) on conflict(username) do update set name=excluded.name,email=coalesce(excluded.email,"User".email),provider=excluded.provider,"providerUsername"=excluded."providerUsername","providerUserGuid"=excluded."providerUserGuid"
 returning id::text,coalesce(email,'')`, u.Username, u.Name, u.Email, u.Provider, u.ProviderUsername, u.ProviderGUID).Scan(&u.UserID, &u.Email)
		if err != nil {
			return err
		}
		groups, _ := json.Marshal(u.Groups)
		roles, _ := json.Marshal(u.Roles)
		_, err = tx.Exec(ctx, `insert into "TemporaryIdentity"(jti,sub,"userId",username,name,email,provider,"providerUsername","providerUserGuid","businessName",groups,roles,"createdAt_utc","updatedAt_utc","isAdmin")
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now() at time zone 'UTC',now() at time zone 'UTC',false)`, key, u.Sub, u.UserID, u.Username, u.Name, u.Email, u.Provider, u.ProviderUsername, u.ProviderGUID, u.Business, string(groups), string(roles))
		return err
	})
}

func (s *Store) Session(ctx context.Context, key, sub string) (Identity, error) {
	var u Identity
	err := s.QueryRow(ctx, `select id::text,"userId",sub,username,name,email,provider,"providerUsername","providerUserGuid","businessName",groups::json,roles::json,scopes::json,namespace from "TemporaryIdentity" where jti=$1 and sub=$2 and "createdAt_utc"> (now() at time zone 'UTC')-interval '12 hours'`, key, sub).Scan(&u.ID, &u.UserID, &u.Sub, &u.Username, &u.Name, &u.Email, &u.Provider, &u.ProviderUsername, &u.ProviderGUID, &u.Business, &u.Groups, &u.Roles, &u.Scopes, &u.Namespace)
	return u, err
}

func (s *Store) End(ctx context.Context, key string) error {
	_, err := s.Exec(ctx, `delete from "TemporaryIdentity" where jti=$1`, key)
	return err
}

func (s *Store) Switch(ctx context.Context, key, sub, name string, roles, scopes []string) error {
	r, _ := json.Marshal(roles)
	p, _ := json.Marshal(scopes)
	tag, err := s.Exec(ctx, `update "TemporaryIdentity" set namespace=nullif($3,''),roles=$4,scopes=$5,"updatedAt_utc"=now() at time zone 'UTC' where jti=$1 and sub=$2`, key, sub, name, string(r), string(p))
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

func (s *Store) EnvironmentID(ctx context.Context, slug string) (string, error) {
	var id string
	err := s.QueryRow(ctx, `select id::text from "Environment" where "appId"=$1`, slug).Scan(&id)
	return id, err
}

func (s *Store) Applications(ctx context.Context, owner string, detail bool) (json.RawMessage, error) {
	var items json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(jsonb_build_object('id',a.id::text,'appId',a."appId",'name',a.name,'owner',json_build_object('name',u.name)) || case when $2 then jsonb_build_object('description',a.description) else '{}'::jsonb end order by a.id),'[]') from "Application" a join "User" u on a.owner=u.id where a.owner=$1::text::integer`, owner, detail).Scan(&items)
	return items, err
}
