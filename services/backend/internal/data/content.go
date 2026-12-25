package data

import (
	"context"
	"encoding/json"
	"time"
)

type Content struct {
	Title, Description, Content, ExternalLink, GithubRepository, Readme, Slug string
	Tags                                                                      []string
	Order                                                                     *int
	IsComplete, IsPublic                                                      bool
	PublishDate                                                               *time.Time
}

func (s *Store) ContentList(ctx context.Context, ns string) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_strip_nulls(json_build_object('externalLink',nullif("externalLink",''),'title',title,'description',description,
 'content',nullif(content,''),'githubRepository',nullif("githubRepository",''),'readme',nullif(readme,''),'order',"order",'isPublic',"isPublic",
 'isComplete',"isComplete",'publishDate',to_char("publishDate_utc",'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),'slug',slug,'tags',tags::json)) order by id),'[]')
 from "Content" where namespace=$1`, ns).Scan(&out)
	return out, err
}
func (s *Store) SaveContent(ctx context.Context, ns string, c Content) (string, bool, error) {
	var id string
	var created bool
	if c.Tags == nil {
		c.Tags = []string{}
	}
	tags, _ := json.Marshal(c.Tags)
	if c.PublishDate != nil {
		utc := c.PublishDate.UTC()
		c.PublishDate = &utc
	}
	err := s.QueryRow(ctx, `insert into "Content"(namespace,slug,title,description,content,"externalLink","githubRepository",readme,"order","isPublic","isComplete",tags,"publishDate_utc")
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
 on conflict(slug) do update set title=excluded.title,description=excluded.description,content=excluded.content,"externalLink"=excluded."externalLink",
 "githubRepository"=excluded."githubRepository",readme=excluded.readme,"order"=excluded."order","isPublic"=excluded."isPublic","isComplete"=excluded."isComplete",tags=excluded.tags,"publishDate_utc"=excluded."publishDate_utc"
 where "Content".namespace=excluded.namespace returning id::text,xmax=0`, ns, c.Slug, c.Title, c.Description, c.Content, c.ExternalLink, c.GithubRepository, c.Readme, c.Order, c.IsPublic, c.IsComplete, string(tags), c.PublishDate).Scan(&id, &created)
	return id, created, err
}
func (s *Store) DeleteContent(ctx context.Context, ns, slug string) (string, error) {
	var id string
	err := s.QueryRow(ctx, `delete from "Content" where namespace=$1 and slug=$2 returning id::text`, ns, slug).Scan(&id)
	return id, err
}
