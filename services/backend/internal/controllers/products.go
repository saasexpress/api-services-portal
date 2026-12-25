package controllers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func subjectToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(auth, "Bearer ") {
			return strings.TrimPrefix(auth, "Bearer ")
		}
		return ""
	}
	return r.Header.Get("X-Forwarded-Access-Token")
}

func (s Server) apply(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("gateway")
	token := subjectToken(r)
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	if err := s.Gateways.Manage(r.Context(), token, ns); err != nil {
		gatewayError(w, err)
		return
	}
	body, err := readRecord(w, r)
	var input struct {
		Name, AppID, Title, Dataset string
		Environments                []struct {
			Name, AppID, Flow, CredentialIssuer string
			Active                              bool
			Services                            []string
		}
	}
	if err != nil || json.Unmarshal(body, &input) != nil || input.Name == "" {
		validation(w, "body", "Invalid record")
		return
	}
	var id string
	var created bool
	if strings.HasSuffix(r.URL.Path, "/products") {
		if input.AppID == "" || input.Dataset != "" {
			var product data.PublicProduct
			if json.Unmarshal(body, &product) != nil {
				validation(w, "body", "Invalid product")
				return
			}
			bound := false
			for _, env := range product.Environments {
				if len(env.Services) > 0 {
					bound = true
				}
			}
			if product.AppID == "" && !bound {
				id, created, err = s.Gateways.PublishPublic(r.Context(), ns, token, product)
			} else {
				id, created, err = s.Gateways.PublishBound(r.Context(), ns, product)
			}
			if err != nil {
				gatewayError(w, err)
				return
			}
			writeBatch(w, id, created)
			return
		}
		for _, e := range input.Environments {
			if e.AppID == "" || e.Name == "" || e.Active || e.CredentialIssuer != "" || len(e.Services) != 0 || e.Flow != "" && e.Flow != "public" {
				unavailable(w, r)
				return
			}
		}
		id, created, err = s.Directory.WriteProduct(r.Context(), ns, body)
	} else {
		if input.Title == "" {
			validation(w, "title", "Title is required")
			return
		}
		scope := ns
		var draft struct{ Organization, OrganizationUnit string }
		if json.Unmarshal(body, &draft) == nil && draft.Organization != "" {
			if _, e := s.Gateways.OrganizationToken(r.Context(), token, draft.Organization, "Dataset.Manage"); e == nil {
				rows, e := s.Directory.OrgDatasets(r.Context(), draft.Organization, input.Name)
				if e != nil {
					gatewayError(w, e)
					return
				}
				if len(rows) == 1 {
					scope = "org/" + draft.Organization
				}
			}
		}
		id, created, err = s.Directory.WriteDraft(r.Context(), scope, body)
	}
	if err != nil {
		validation(w, "body", "Unable to apply record")
		return
	}
	writeBatch(w, id, created)
}

func (s Server) managed(w http.ResponseWriter, r *http.Request, id string, vars map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil || !(slices.Contains(u.Roles, "api-owner") || slices.Contains(u.Roles, "provider-user")) {
		gatewayError(w, business.Forbidden)
		return
	}
	if id == "b9f31a" {
		products, err := s.Directory.ManagedProducts(r.Context(), *u.Namespace)
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"allProductsByNamespace": products}})
		return
	}
	if err := s.Gateways.Manage(r.Context(), r.Header.Get("X-Forwarded-Access-Token"), *u.Namespace); err != nil {
		gatewayError(w, err)
		return
	}
	var pk string
	var input struct {
		Name    string
		Dataset *struct {
			Connect       *struct{ ID string }
			DisconnectAll bool
		}
	}
	if json.Unmarshal(vars["id"], &pk) != nil || json.Unmarshal(vars["data"], &input) != nil {
		validation(w, "variables", "Invalid product")
		return
	}
	var dataset *string
	if d := input.Dataset; d != nil {
		if d.Connect != nil && d.Connect.ID != "" {
			dataset = &d.Connect.ID
		} else if !d.DisconnectAll {
			validation(w, "dataset", "Invalid connection")
			return
		}
	}
	if err := s.Directory.EditProduct(r.Context(), *u.Namespace, pk, input.Name, input.Dataset != nil, dataset); err != nil {
		validation(w, "data", "Unable to edit product")
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{"updateProduct": map[string]string{"id": pk}}})
}

func (s Server) preview(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("gateway")
	token := subjectToken(r)
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	if err := s.Gateways.Manage(r.Context(), token, ns); err != nil {
		gatewayError(w, err)
		return
	}
	if strings.HasSuffix(r.Pattern, "/products") {
		items, err := s.Directory.ExportProducts(r.Context(), ns)
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, items)
		return
	}
	id := r.PathValue("id")
	rows, err := s.Directory.Preview(r.Context(), id, false, ns)
	if err != nil {
		failed(w)
		return
	}
	result, err := s.Gateways.Catalog(r.Context(), rows, false, id != "")
	if err != nil {
		failed(w)
		return
	}
	if id == "" {
		write(w, 200, catalogList(result))
		return
	}
	if len(result) == 0 {
		validation(w, "id", "No products for dataset found")
		return
	}
	write(w, 200, catalogItem(result[0], true))
}
