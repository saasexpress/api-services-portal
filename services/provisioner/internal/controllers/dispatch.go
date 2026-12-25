package controllers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"mime/multipart"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
	"gopkg.in/yaml.v3"
)

var providers = map[string]string{
	"Information":                "info",
	"GatewayService":             "gwa",
	"GatewayKey":                 "gwa",
	"GatewayKeySet":              "gwa",
	"GatewayConsumer":            "gwa",
	"Product":                    "aps",
	"Application":                "aps",
	"ServiceAccess":              "aps",
	"IntegrationAllowedServices": "css",
}

func (s *Server) process(ctx context.Context, sets []resourceSet, env, action string) (outcome, error) {
	result := outcome{Results: []M{}}
	if action == "preview" {
		docs := []M{}
		for _, set := range sets {
			docs = append(docs, set.Documents...)
		}
		result.Preview = &docs
		return result, nil
	}
	for _, set := range sets {
		for _, doc := range set.Documents {
			if providers[str(doc["kind"])] == "" {
				return result, bad("Unknown resource kind")
			}
		}
	}
	for _, set := range sets {
		a := action
		if a == "delete" && set.Delete == "apply" {
			a = "apply"
		}
		batches := map[string][]M{}
		var order []string
		for _, doc := range set.Documents {
			p := providers[str(doc["kind"])]
			if batches[p] == nil {
				order = append(order, p)
			}
			batches[p] = append(batches[p], doc)
		}
		for _, p := range order {
			docs := batches[p]
			var details any
			var err error
			switch p {
			case "info":
				v := M{}
				for _, doc := range docs {
					maps.Copy(v, obj(doc["data"]))
				}
				details = v
			case "gwa":
				details, err = s.publish(ctx, set.Gateway, env, a, docs)
			case "aps":
				details, err = s.directory(ctx, set.Gateway, a, docs)
			case "css":
				if a == "diff" {
					details = M{"message": "Callback omitted for dry run"}
				} else {
					details, err = s.callback(ctx, docs)
				}
			}
			status := "applied"
			if err != nil {
				result.Failed++
				status = "failed"
				details = M{"message": p + " batch failed"}
			} else {
				result.Applied++
			}
			result.Results = append(result.Results, M{"provider": p, "status": status, "details": details})
		}
	}
	return result, nil
}

func (s *Server) publish(ctx context.Context, gw, env, a string, docs []M) (any, error) {
	if gw == "" {
		return nil, bad("Gateway is required")
	}
	path := "namespaces/" + esc(gw) + "/gateway"
	client := s.Gateway[env]
	if a == "delete" {
		prefix := "ns." + gw + "."
		for _, tag := range arr(docs[0]["tags"]) {
			if qualifier, ok := strings.CutPrefix(str(tag), prefix); ok && qualifier != "" {
				err := client.Do(ctx, "DELETE", path+"/"+esc(qualifier), nil, nil)
				return M{"message": "config deleted for " + gw + "." + qualifier}, err
			}
		}
		return nil, bad("Missing qualifier tag")
	}
	config := M{"_format_version": "3.0"}
	fields := map[string]string{
		"GatewayService":  "services",
		"GatewayKey":      "keys",
		"GatewayKeySet":   "key_sets",
		"GatewayConsumer": "consumers",
	}
	for _, d := range docs {
		v := maps.Clone(d)
		delete(v, "kind")
		k := fields[str(d["kind"])]
		config[k] = append(arr(config[k]), v)
	}
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, err := form.CreateFormFile("configFile", "config.yaml")
	if err != nil {
		return nil, err
	}
	if err = yaml.NewEncoder(part).Encode(config); err != nil {
		return nil, err
	}
	if err = form.WriteField("dryRun", strconv.FormatBool(a == "diff")); err != nil {
		return nil, err
	}
	if err = form.Close(); err != nil {
		return nil, err
	}
	var out any
	err = client.Request(ctx, "PUT", path, form.FormDataContentType(), &buf, &out)
	return out, err
}

func (s *Server) callback(ctx context.Context, docs []M) (any, error) {
	if s.CSS.Base == "" || s.CSS.ID == "" || s.CSS.TokenURL == "" || os.Getenv("CSS_JWK_PATH") == "" {
		return M{"message": "common-sso client is not configured; skipped"}, nil
	}
	for _, d := range docs {
		v := maps.Clone(d)
		delete(v, "kind")
		if err := s.CSS.Do(ctx, "PUT", "requests/"+esc(str(v["integrationId"]))+"/p2p-allowed-access", v, nil); err != nil {
			return nil, err
		}
	}
	return M{"message": "resources applied to Common SSO"}, nil
}

func skipped(reason string) M { return M{"status": 422, "result": "skipped", "reason": reason} }
func (s *Server) directory(ctx context.Context, gw, a string, docs []M) (any, error) {
	results := []any{}
	products := map[string][]M{}
	if a == "diff" {
		return []M{skipped("DirectoryService does not support action diff")}, nil
	}
	for _, doc := range docs {
		var result any
		var err error
		v := maps.Clone(doc)
		delete(v, "kind")
		switch {
		case doc["kind"] == "ServiceAccess":
			result, err = s.serviceAccess(ctx, v, a, products)
		case a == "delete":
			result = skipped("DirectoryService does not support delete for " + str(doc["kind"]))
		case doc["kind"] == "Product":
			err = s.APS.Do(ctx, "PUT", "gateways/"+esc(gw)+"/products", v, &result)
		case doc["kind"] == "Application":
			v["namespace"] = gw
			err = s.Feed.Do(ctx, "PUT", "Application", v, &result)
		}
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (s *Server) serviceAccess(ctx context.Context, v M, a string, products map[string][]M) (any, error) {
	var result any
	if a == "delete" || v["_action"] == "delete" {
		err := s.Feed.Do(ctx, "DELETE", "ServiceAccess/"+esc(str(v["name"])), nil, &result)
		if errors.Is(err, data.Status(404)) {
			return skipped("Already absent"), nil
		}
		return result, err
	}
	p := obj(v["product"])
	gw := str(p["gatewayId"])
	if _, ok := products[gw]; !ok {
		var rows []M
		if err := s.APS.Do(ctx, "GET", "gateways/"+esc(gw)+"/products", nil, &rows); err != nil {
			return nil, err
		}
		products[gw] = rows
	}
	var id string
	for _, row := range products[gw] {
		if row["name"] == p["name"] {
			for _, e := range arr(row["environments"]) {
				if obj(e)["name"] == p["environment"] {
					id = str(obj(e)["appId"])
				}
			}
		}
	}
	if id == "" {
		return skipped(fmt.Sprintf("Product environment %v not found", p["environment"])), nil
	}
	for _, delay := range []time.Duration{0, 500, 1000, 2000, 4000} {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay * time.Millisecond):
		}
		var rows []M
		if err := s.Feed.Do(ctx, "GET", "GatewayConsumer/username/"+esc(str(v["consumer"])), nil, &rows); err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			payload := M{
				"name":               v["name"],
				"active":             true,
				"aclEnabled":         false,
				"consumerType":       "client",
				"consumer":           v["consumer"],
				"application":        v["application"],
				"productEnvironment": id,
			}
			err := s.Feed.Do(ctx, "PUT", "ServiceAccess", payload, &result)
			return result, err
		}
	}
	return skipped("Consumer has not been synced from Kong"), nil
}
