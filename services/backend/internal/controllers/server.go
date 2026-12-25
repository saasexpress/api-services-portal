package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

type Server struct {
	Gateways    business.Gateways
	Directory   business.Directory
	Auth        *business.Auth
	UI, Gateway *url.URL
	Queries     map[string]string
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func validation(w http.ResponseWriter, key, message string) {
	write(w, 422, map[string]any{"code": "validation_error", "message": "Validation Failed", "fields": map[string]any{key: map[string]string{"message": message}}})
}

func (s Server) Handler() http.Handler {
	mux := http.NewServeMux()
	registerContracts(mux)
	s.authRoutes(mux)
	s.sdxRoutes(mux)
	s.specRoutes(mux)
	s.runtimeRoutes(mux)
	s.edgeRoutes(mux)
	s.connectionRoutes(mux)
	mux.HandleFunc("GET /ds/api/v3/gateways/{gateway}/report/consumer-access", s.consumerReport)
	mux.HandleFunc("GET /ds/api/v3/gateways/{gateway}/report/consumer-requests", s.consumerReport)
	mux.HandleFunc("PUT /ds/api/v3/gateways/{gateway}/pattern", s.gatewayPattern)
	for _, route := range []string{"PUT /ds/api/v2/namespaces/{gateway}/gateway", "PUT /ds/api/v3/gateways/{gateway}/services"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			ns := r.PathValue("gateway")
			if ns == "." || ns == ".." || strings.ContainsAny(ns, "/#?%") {
				validation(w, "gateway", "Invalid gateway")
				return
			}
			if s.Gateway == nil {
				unavailable(w, r)
				return
			}
			r.URL.Path = "/gw/api/v2/namespaces/" + ns + "/gateway"
			r.URL.RawPath = ""
			mux.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("PUT /ds/api/v3/organizations/{org}", s.organizationRecords)
	for _, pair := range [][2]string{{"v2", "namespaces"}, {"v3", "gateways"}} {
		base := "/ds/api/" + pair[0] + "/organizations/{org}/"
		mux.HandleFunc("GET "+base+pair[1], s.organizationGateways)
		mux.HandleFunc("GET "+base+"activity", s.organizationGateways)
		mux.HandleFunc("GET "+base+"roles", s.organizationAccess)
		mux.HandleFunc("GET "+base+"datasets/{$}", s.organizationRecords)
		for _, spec := range []string{"GET /datasets", "PUT /datasets", "GET /datasets/{name}", "DELETE /datasets/{name}"} {
			method, path, _ := strings.Cut(spec, " /")
			mux.HandleFunc(method+" "+base+path, s.organizationRecords)
		}
		mux.HandleFunc("GET "+base+"access", s.organizationAccess)
		mux.HandleFunc("PUT "+base+"access", s.organizationAccess)
		mux.HandleFunc("DELETE "+base+"{unit}/"+pair[1]+"/{gateway}", s.organizationGateways)
	}
	mux.HandleFunc("PUT /ds/api/v3/organizations/{org}/{unit}/gateways/{gateway}", s.assign)
	mux.HandleFunc("PUT /ds/api/namespaces/{gateway}/issuers", s.issuerAPI)
	mux.HandleFunc("GET /ds/api/v3/gateways/{gateway}/links", s.gatewayRecord)
	mux.HandleFunc("POST /ds/api/v3/gateways/{gateway}/consumers", s.generate)
	mux.HandleFunc("PUT /ds/api/v3/gateways/{gateway}/consumers/{client}", s.generate)
	mux.HandleFunc("GET /ds/api/v3/gateways/{gateway}/services", s.routeSummary)
	mux.HandleFunc("GET /ds/api/v2/namespaces/{gateway}/gateway", s.routeSummary)
	mux.HandleFunc("GET /ds/api/namespaces", s.gateway)
	mux.HandleFunc("GET /ds/api/namespaces/report", s.workbook)
	mux.HandleFunc("PUT /ds/api/namespaces/{gateway}/contents", s.content)
	mux.HandleFunc("GET /ds/api/v2/namespaces/{gateway}/contents", s.content)
	mux.HandleFunc("PUT /ds/api/v2/namespaces/{gateway}/contents", s.content)
	mux.HandleFunc("DELETE /ds/api/v2/namespaces/{gateway}/contents/{slug}", s.content)
	mux.HandleFunc("PUT /ds/api/namespaces/{gateway}/products", s.apply)
	mux.HandleFunc("PUT /ds/api/namespaces/{gateway}/datasets", s.apply)
	mux.HandleFunc("PUT /ds/api/v2/organizations/{org}/{unit}/namespaces/{gateway}", s.assign)
	for _, base := range []string{"/ds/api/v2/namespaces/", "/ds/api/v3/gateways/"} {
		mux.HandleFunc("GET "+base+"report", s.workbook)
		mux.HandleFunc("GET "+base+"{gateway}", s.gatewayRecord)
		mux.HandleFunc("GET "+base+"{gateway}/datasets/{name}", s.gatewayRecord)
		mux.HandleFunc("DELETE "+base+"{gateway}/environments/{appId}", s.gatewayRecord)
		mux.HandleFunc("DELETE "+base+"{gateway}/products/{appId}", s.gatewayRecord)
		mux.HandleFunc("GET "+base+"{gateway}/activity", s.activityAPI)
		mux.HandleFunc("GET "+base+"{gateway}/issuers", s.issuerAPI)
		mux.HandleFunc("PUT "+base+"{gateway}/issuers", s.issuerAPI)
		mux.HandleFunc("DELETE "+base+"{gateway}/issuers/{name}", s.issuerAPI)
		mux.HandleFunc("GET "+base+"{gateway}/directory", s.preview)
		mux.HandleFunc("GET "+base+"{gateway}/directory/{id}", s.preview)
		mux.HandleFunc("GET "+base+"{gateway}/products", s.preview)
		mux.HandleFunc("PUT "+base+"{gateway}/datasets", s.apply)
		mux.HandleFunc("PUT "+base+"{gateway}/products", s.apply)
	}
	mux.HandleFunc("GET /ds/api/v3/routes/availability", s.available)
	mux.HandleFunc("PUT /admin/switch", s.switchGateway)
	mux.HandleFunc("PUT /admin/switch/{gateway}", s.switchGateway)
	mux.HandleFunc("GET /ds/api/v3/gateways", s.gateway)
	mux.HandleFunc("GET /ds/api/v2/namespaces", s.gateway)
	mux.HandleFunc("POST /ds/api/v2/namespaces", s.gateway)
	mux.HandleFunc("DELETE /ds/api/v2/namespaces/{gateway}", s.gateway)
	mux.HandleFunc("POST /ds/api/v3/gateways", s.gateway)
	mux.HandleFunc("DELETE /ds/api/v3/gateways/{gateway}", s.gateway)
	mux.HandleFunc("GET /about", about)
	mux.HandleFunc("/", unavailable)
	if s.UI != nil {
		ui := httputil.NewSingleHostReverseProxy(s.UI)
		for _, path := range []string{"/{$}", "/home", "/home/", "/auth_callback", "/manager/", "/docs/", "/content/", "/devportal/", "/profile", "/login", "/redirect/", "/signout", "/_next/", "/favicon.ico", "/robots.txt", "/images/", "/fonts/", "/assets/"} {
			mux.Handle("GET "+path, ui)
		}
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if s.Directory.Ping(ctx) != nil {
			write(w, 503, map[string]string{"status": "loading"})
			return
		}
		write(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /ds/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `</ds/api/v3/openapi.yaml>; rel="service-desc"`)
		w.WriteHeader(204)
	})
	for _, version := range []string{"v1", "v2", "v3"} {
		base := "/ds/api"
		if version != "v1" {
			base += "/" + version
		}
		mux.HandleFunc("GET "+base+"/directory", s.directory(version == "v1"))
		mux.HandleFunc("GET "+base+"/directory/{id}", s.directory(version == "v1"))
		if version != "v3" {
			mux.HandleFunc("GET "+base+"/documentation", s.document)
			mux.HandleFunc("GET "+base+"/documentation/{slug}", s.document)
		}
		mux.HandleFunc("GET "+base+"/identifiers/{type}", func(w http.ResponseWriter, r *http.Request) {
			id, ok := business.Identifier(version, r.PathValue("type"))
			if !ok {
				validation(w, "type", "Unknown identifier type")
				return
			}
			write(w, 200, id)
		})
		if version == "v1" {
			continue
		}
		mux.HandleFunc("GET "+base+"/roles", func(w http.ResponseWriter, r *http.Request) { write(w, 200, business.Roles) })
		mux.HandleFunc("GET "+base+"/organizations", func(w http.ResponseWriter, r *http.Request) {
			items, err := s.Directory.Organizations(r.Context())
			if err != nil {
				failed(w)
				return
			}
			write(w, 200, items)
		})
		mux.HandleFunc("GET "+base+"/organizations/{org}", func(w http.ResponseWriter, r *http.Request) {
			items, err := s.Directory.Units(r.Context(), r.PathValue("org"))
			if errors.Is(err, pgx.ErrNoRows) {
				validation(w, "org", "Organization not found.")
				return
			}
			if err != nil {
				failed(w)
				return
			}
			write(w, 200, map[string]any{"orgUnits": items})
		})
	}
	if s.Gateway != nil {
		proxy := httputil.NewSingleHostReverseProxy(s.Gateway)
		original := proxy.Director
		proxy.Director = func(r *http.Request) {
			for from, to := range map[string]string{"/gw/api/v2/": "/v2/", "/gw/api/v3/gateways/": "/v2/namespaces/"} {
				r.URL.Path = strings.Replace(r.URL.Path, from, to, 1)
				r.URL.RawPath = strings.Replace(r.URL.RawPath, from, to, 1)
			}
			original(r)
			r.Host = r.URL.Host
			r.Header.Del("Cookie")
			r.Header.Set("Accept", "application/json")
			if r.Header.Get("Authorization") == "" {
				r.Header.Set("Authorization", "Bearer "+r.Header.Get("X-Forwarded-Access-Token"))
			}
		}
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			w.WriteHeader(400)
			w.Write([]byte("error reaching api"))
		}
		mux.Handle("/gw/api/", proxy)
	}
	mux.Handle("POST /gql/api", s.graphql(http.HandlerFunc(unavailable)))
	return mux
}

func failed(w http.ResponseWriter) {
	write(w, 500, map[string]string{"message": "Internal Server Error"})
}

func unavailable(w http.ResponseWriter, r *http.Request) {
	write(w, 501, map[string]string{"error": "not_implemented"})
}
