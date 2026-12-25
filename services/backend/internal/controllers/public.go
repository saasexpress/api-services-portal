package controllers

import (
	"encoding/json"
	"errors"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func (s Server) directory(v1 bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		entries, err := s.Directory.Products(r.Context(), id, v1)
		if err != nil {
			failed(w)
			return
		}
		result, err := s.Gateways.Catalog(r.Context(), entries, v1, id != "")
		if err != nil {
			failed(w)
			return
		}
		if !v1 && id == "" {
			write(w, 200, catalogList(result))
			return
		}
		if !v1 && len(result) > 0 {
			write(w, 200, catalogItem(result[0], false))
			return
		}
		if id == "" {
			write(w, 200, result)
		} else if len(result) == 0 {
			w.WriteHeader(204)
		} else {
			write(w, 200, result[0])
		}
	}
}

func (s Server) document(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	doc, err := s.Directory.Docs(r.Context(), slug)
	if errors.Is(err, pgx.ErrNoRows) {
		write(w, 422, map[string]string{"message": "Document '" + slug + "' Not Found"})
		return
	}
	if err != nil {
		failed(w)
		return
	}
	write(w, 200, doc)
}

func (s Server) available(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fields := map[string]any{}
	for _, key := range []string{"serviceName", "gatewayId"} {
		if !q.Has(key) {
			fields[key] = map[string]string{"message": "'" + key + "' is required"}
		}
	}
	if len(fields) > 0 {
		write(w, 422, map[string]any{"code": "validation_error", "message": "", "fields": fields})
		return
	}
	taken, err := s.Directory.RouteNames(r.Context())
	if err != nil {
		failed(w)
		return
	}
	if s.Gateways.KC.Kong != "" {
		if err = s.Gateways.KC.LiveRouteNames(r.Context(), taken); err != nil {
			gatewayError(w, err)
			return
		}
	}
	write(w, 200, business.Availability(q.Get("serviceName"), q.Get("gatewayId"), taken))
}

func (s Server) content(w http.ResponseWriter, r *http.Request) {
	ns, token, ctx := r.PathValue("gateway"), subjectToken(r), r.Context()
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	read := r.Method == "GET" || r.Method == "HEAD"
	if err := s.Gateways.ContentAccess(ctx, token, ns, read); err != nil {
		gatewayError(w, err)
		return
	}
	if read {
		items, err := s.Directory.ContentList(ctx, ns)
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, items)
		return
	}
	if r.Method == "DELETE" {
		id, err := s.Directory.DeleteContent(ctx, ns, r.PathValue("slug"))
		if err != nil {
			validation(w, "slug", "Content not found")
			return
		}
		write(w, 200, batchResult{200, "deleted", id, []any{}})
		return
	}
	var record data.Content
	raw, err := readRecord(w, r)
	if err != nil || json.Unmarshal(raw, &record) != nil || record.Slug == "" || record.Title == "" || record.Description == "" {
		validation(w, "body", "Missing or invalid content")
		return
	}
	id, created, err := s.Directory.SaveContent(ctx, ns, record)
	if err != nil {
		validation(w, "slug", "Content unavailable")
		return
	}
	writeBatch(w, id, created)
}
