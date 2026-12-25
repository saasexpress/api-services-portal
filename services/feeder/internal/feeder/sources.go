package feeder

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

func (s *Server) datasets(ctx context.Context, key string) error {
	for start := 0; ; {
		var rows []record
		last := key != ""
		if key != "" {
			var one struct{ Result record }
			if err := s.request(ctx, "GET", s.ckan+"/api/action/package_show?include_users=false&include_groups=true&id="+url.QueryEscape(key), nil, &one); err != nil {
				return err
			}
			rows = []record{one.Result}
		} else {
			var page struct {
				Result struct {
					Count   int
					Results []record
				}
			}
			if err := s.request(ctx, "GET", s.ckan+fmt.Sprintf("/api/action/package_search?fq=groups:(bc-government-api-registry)&rows=100&start=%d", start), nil, &page); err != nil {
				return err
			}
			rows = page.Result.Results
			start += len(rows)
			if len(rows) == 0 {
				return nil
			}
			last = start >= page.Result.Count
		}
		for _, r := range rows {
			if r == nil {
				return fmt.Errorf("missing CKAN dataset")
			}
			tags := []any{}
			for _, tag := range list(r["tags"]) {
				tags = append(tags, obj(tag)["name"])
			}
			r["tags"] = tags
			hash("ckan", r)
			if err := s.send(ctx, "PUT", "/feed/Dataset", r, "ckan"); err != nil {
				return err
			}
		}
		if last {
			return nil
		}
	}
}

func (s *Server) organizations(ctx context.Context) error {
	base := s.ckan + "/api/3/action/organization_"
	var roots []record
	children := map[string][]record{}
	for offset := 0; ; offset += 1000 {
		var page struct{ Result []string }
		if err := s.request(ctx, "GET", base+"list?limit=1000&offset="+strconv.Itoa(offset), nil, &page); err != nil {
			return err
		}
		if len(page.Result) == 0 {
			break
		}
		for _, id := range page.Result {
			var item struct{ Result record }
			if err := s.request(ctx, "GET", base+"show?include_users=false&include_groups=true&id="+url.QueryEscape(id), nil, &item); err != nil {
				return err
			}
			r := item.Result
			if r == nil {
				return fmt.Errorf("missing CKAN organization")
			}
			hash("ckan", r)
			groups := list(r["groups"])
			if len(groups) == 0 {
				roots = append(roots, r)
			}
			for _, g := range groups {
				parent := str(obj(g)["name"])
				children[parent] = append(children[parent], r)
			}
		}
	}
	for _, r := range roots {
		r["orgUnits"] = append([]record{}, children[str(r["name"])]...)
		if err := s.send(ctx, "PUT", "/feed/Organization", r, "ckan"); err != nil {
			return err
		}
	}
	return nil
}

var queries = []struct {
	id, expr string
	step     int
}{
	{
		"konglog_namespace_consumer_daily",
		"sum(increase(konglog_service_consumer_counter[1d])) by (consumer,namespace)",
		86400,
	},
	{
		"kong_http_requests_daily_service_code",
		"sum(increase(kong_http_requests_total[1d])) by (service,code) != 0",
		86400,
	},
	{
		"kong_http_requests_hourly_service",
		"sum(increase(kong_http_requests_total[60m])) by (service,namespace) != 0",
		3600,
	},
	{"kong_http_requests_hourly_namespace", "sum(increase(kong_http_requests_total[60m])) by (namespace)", 3600},
	{"kong_http_requests_daily_namespace", "sum(increase(kong_http_requests_total[1d])) by (namespace)", 86400},
	{"kong_http_requests_daily", "sum(increase(kong_http_requests_total[1d]))", 86400},
	{
		"konglog_service_consumer_hourly",
		"sum(increase(konglog_service_consumer_counter[60m])) by (consumer,service) != 0",
		3600,
	},
}

func (s *Server) metrics(ctx context.Context, days int) error {
	now := time.Now()
	for d := range days {
		day := time.Date(now.Year(), now.Month(), now.Day()-d, 0, 0, 0, 0, now.Location())
		target := day.Format(time.DateOnly)
		for i, q := range queries {
			params := url.Values{"query": {q.expr}, "step": {strconv.Itoa(q.step)}}
			end := strconv.FormatInt(day.Unix()+86399, 10)
			path := "/api/v1/query"
			if i == 0 {
				params.Set("time", end)
			} else {
				path += "_range"
				params.Set("start", strconv.FormatInt(day.Unix(), 10))
				params.Set("end", end)
			}
			var page struct{ Data struct{ Result []record } }
			if err := s.request(ctx, "GET", s.prom+path+"?"+params.Encode(), nil, &page); err != nil {
				return err
			}
			for _, r := range page.Data.Result {
				labels, _ := json.Marshal(r["metric"])
				r["id"] = q.id + "." + target + "." + string(labels)
				r["day"] = target
				r["query"] = q.id
				if v, ok := r["value"]; ok {
					r["values"] = []any{v}
				}
				if err := s.send(ctx, "PUT", "/feed/Metric", r, "prometheus"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
