package controllers

import (
	"encoding/json"
	"net/http"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func (s Server) services(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx, ns := r.Context(), *u.Namespace
	if err := s.Gateways.Manage(ctx, subjectToken(r), ns); err != nil {
		gatewayError(w, err)
		return
	}
	out := map[string]any{}
	var id, name string
	var days []string
	if v["days"] != nil && json.Unmarshal(v["days"], &days) != nil {
		validation(w, "days", "Invalid days")
		return
	}
	query := "kong_http_requests_hourly_namespace"
	if doc == "232878" || doc == "423efa" || doc == "f190c0" {
		if json.Unmarshal(v["service"], &name) != nil || name == "" {
			validation(w, "service", "Invalid service")
			return
		}
		query = "kong_http_requests_hourly_service"
	} else {
		if doc == "447aac" || doc == "6bbb90" || doc == "58458d" {
			if json.Unmarshal(v["id"], &id) != nil || id == "" {
				validation(w, "id", "Invalid service ID")
				return
			}
		}
		rows, err := s.Gateways.ServiceViews(ctx, ns, id)
		if err != nil {
			gatewayError(w, err)
			return
		}
		if id == "" {
			out["allGatewayServicesByNamespace"] = rows
		} else {
			out["GatewayService"] = nil
			if len(rows) > 0 {
				out["GatewayService"] = rows[0]
			}
		}
	}
	if doc != "447aac" && doc != "6bbb90" {
		if doc == "91cd73" || doc == "58458d" {
			query = "kong_http_requests_daily_namespace"
		}
		root := "allGatewayServiceMetricsByNamespace"
		if doc == "232878" || doc == "418f05" || doc == "91cd73" || doc == "58458d" || doc == "7f474b" || doc == "f190c0" {
			root = "allMetrics"
		}
		metrics, err := s.Directory.Metrics(ctx, ns, query, name, days)
		if err != nil {
			gatewayError(w, err)
			return
		}
		out[root] = metrics
	}
	write(w, 200, map[string]any{"data": out})
}

func (s Server) serviceFilters(w http.ResponseWriter, r *http.Request, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	var ns string
	if !ok || u.Namespace == nil || json.Unmarshal(v["namespace"], &ns) != nil || ns != *u.Namespace {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx := r.Context()
	if err := s.Gateways.Manage(ctx, subjectToken(r), ns); err != nil {
		gatewayError(w, err)
		return
	}
	options, err := s.Directory.AccessView(ctx, ns, "92a948")
	if err != nil {
		gatewayError(w, err)
		return
	}
	var result map[string]any
	if json.Unmarshal(options, &result) != nil || result == nil {
		failed(w)
		return
	}
	plugins, err := s.Gateways.ServicePlugins(ctx, ns)
	if err != nil {
		gatewayError(w, err)
		return
	}
	result["allGatewayPluginsByNamespace"] = plugins
	write(w, 200, map[string]any{"data": result})
}

func (s Server) routeSummary(w http.ResponseWriter, r *http.Request) {
	token := subjectToken(r)
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	rows, err := s.Gateways.GatewayRoutes(r.Context(), token, r.PathValue("gateway"))
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, rows)
}
