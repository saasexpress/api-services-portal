package controllers

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) environment(w http.ResponseWriter, r *http.Request, doc string, vars map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil || !(slices.Contains(u.Roles, "api-owner") || slices.Contains(u.Roles, "provider-user")) {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx := r.Context()
	ns := *u.Namespace
	var id, name string
	var result any
	var err error
	if doc == "b40df8" || doc == "23a92e" || doc == "014de0" || doc == "5561d1" {
		if err = s.Gateways.Manage(ctx, r.Header.Get("X-Forwarded-Access-Token"), ns); err != nil {
			gatewayError(w, err)
			return
		}
	}
	var root string
	switch doc {
	case "9db2f5", "021c11":
		var requested string
		if json.Unmarshal(vars["ns"], &requested) != nil || requested != ns {
			gatewayError(w, business.Forbidden)
			return
		}
		root = "allGatewayServices"
		services, e := s.Gateways.KC.Services(ctx, ns)
		if e != nil {
			gatewayError(w, e)
			return
		}
		result, err = s.Directory.ServiceList(ctx, ns, services)
	case "db328d", "8214eb", "40235f":
		root = "OwnedEnvironment"
		if doc == "40235f" {
			root = "Environment"
		}
		if json.Unmarshal(vars["id"], &id) != nil {
			validation(w, "id", "Invalid ID")
			return
		}
		result, err = s.Directory.Owned(ctx, ns, id)
	case "b40df8":
		root = "createProduct"
		if json.Unmarshal(vars["name"], &name) != nil || name == "" {
			validation(w, "name", "Invalid product")
			return
		}
		appID, _ := business.Identifier("v3", "product")
		body, _ := json.Marshal(map[string]string{"name": name, "appId": appID})
		id, _, err = s.Directory.WriteProduct(ctx, ns, body)
		result = map[string]string{"name": name, "id": id}
	case "23a92e":
		root = "createEnvironment"
		var product string
		if json.Unmarshal(vars["product"], &product) != nil || json.Unmarshal(vars["name"], &name) != nil || name == "" {
			validation(w, "name", "Invalid environment")
			return
		}
		appID, _ := business.Identifier("v3", "environment")
		id, err = s.Directory.NewEnvironment(ctx, ns, product, name, appID)
		result = map[string]string{"name": name, "id": id}
	case "5561d1":
		root = "updateEnvironment"
		var active *bool
		if json.Unmarshal(vars["id"], &id) != nil || json.Unmarshal(vars["active"], &active) != nil || active == nil {
			validation(w, "active", "Expected activation status")
			return
		}
		raw, e := s.Directory.Owned(ctx, ns, id)
		var current struct {
			Active, Approval                 bool
			Flow, AdditionalDetailsToRequest string
			Legal, CredentialIssuer          *data.Ref
			Services                         []data.Ref
		}
		if e != nil || json.Unmarshal(raw, &current) != nil {
			gatewayError(w, business.Forbidden)
			return
		}
		update := data.Environment{Active: *active, Approval: current.Approval, Flow: current.Flow, AdditionalDetailsToRequest: current.AdditionalDetailsToRequest}
		update.Legal.Connect, update.CredentialIssuer.Connect, update.Services.Connect = current.Legal, current.CredentialIssuer, current.Services
		name, err = s.Gateways.Configure(ctx, ns, id, update)
		result = map[string]any{"name": name, "id": id, "active": *active}
	case "014de0":
		root = "updateEnvironment"
		var e data.Environment
		if json.Unmarshal(vars["id"], &id) != nil || json.Unmarshal(vars["data"], &e) != nil {
			validation(w, "data", "Invalid environment")
			return
		}
		name, err = s.Gateways.Configure(ctx, ns, id, e)
		result = map[string]string{"name": name, "id": id}
	}
	if err == business.Unsupported {
		unavailable(w, r)
		return
	}
	if err != nil {
		write(w, 200, map[string]any{"errors": []map[string]string{{"message": "Unable to process environment"}}})
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{root: result}})
}

func (s Server) removeCatalog(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	if err := s.Gateways.Manage(r.Context(), subjectToken(r), *u.Namespace); err != nil {
		gatewayError(w, err)
		return
	}
	var id string
	if json.Unmarshal(v["id"], &id) != nil || id == "" {
		validation(w, "id", "Invalid identifier")
		return
	}
	product := doc == "51da16" || doc == "8cdc18"
	if !product && doc != "e89d3a" {
		var force bool
		if json.Unmarshal(v["force"], &force) != nil || force {
			unavailable(w, r)
			return
		}
	}
	name, err := s.Directory.RemoveCatalogItem(r.Context(), *u.Namespace, id, product)
	if err != nil {
		write(w, 200, map[string]any{"errors": []map[string]string{{"message": "Product or environment unavailable or still in use"}}})
		return
	}
	result := map[string]any{"forceDeleteEnvironment": true}
	if product {
		result = map[string]any{"deleteProduct": data.Ref{ID: id}}
	} else if doc == "54b531" || doc == "55bb3d" {
		result["forceDeleteEnvironment"] = map[string]string{"name": name, "id": id}
	} else if doc == "e89d3a" {
		result = map[string]any{"deleteEnvironment": map[string]string{"id": id, "name": name}}
	}
	write(w, 200, map[string]any{"data": result})
}
