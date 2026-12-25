package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) submit(w http.ResponseWriter, r *http.Request, vars map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok {
		gatewayError(w, business.Forbidden)
		return
	}
	raw, err := json.Marshal(vars)
	var req data.AccessRequest
	if err != nil || json.Unmarshal(raw, &req) != nil {
		validation(w, "variables", "Invalid access request")
		return
	}
	result, err := s.Gateways.Submit(r.Context(), u, req)
	if errors.Is(err, data.ErrRequest) || errors.Is(err, business.InvalidCertificate) {
		write(w, 200, map[string]any{"errors": []map[string]string{{"message": err.Error()}}})
		return
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}

func (s Server) accessView(w http.ResponseWriter, r *http.Request, id string, vars map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok {
		gatewayError(w, business.Forbidden)
		return
	}
	if id == "92a948" {
		var ns string
		if u.Namespace == nil || json.Unmarshal(vars["namespace"], &ns) != nil || ns != *u.Namespace {
			gatewayError(w, business.Forbidden)
			return
		}
	}
	if raw := vars["filter"]; raw != nil {
		var filter map[string]any
		if json.Unmarshal(raw, &filter) != nil {
			validation(w, "filter", "Invalid consumer filter")
			return
		}
		var products, envs []string
		var labels []data.LabelFilter
		if filter["labels"] != nil {
			b, _ := json.Marshal(filter["labels"])
			if json.Unmarshal(b, &labels) != nil {
				validation(w, "labels", "Invalid filter")
				return
			}
			delete(filter, "labels")
		}
		for _, f := range []struct {
			key  string
			dest *[]string
		}{{"products", &products}, {"environments", &envs}} {
			if filter[f.key] != nil {
				b, _ := json.Marshal(filter[f.key])
				if json.Unmarshal(b, f.dest) != nil {
					validation(w, "filter", "Invalid selection")
					return
				}
				delete(filter, f.key)
			}
		}
		for _, v := range filter {
			if a, ok := v.([]any); ok && len(a) == 0 {
				continue
			}
			if v != nil && v != false {
				unavailable(w, r)
				return
			}
		}
		if id == "0c6fa7" && len(products)+len(envs)+len(labels) > 0 {
			if err := s.Gateways.CanReadAccess(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token")); err != nil {
				gatewayError(w, err)
				return
			}
			result, err := s.Directory.FilterConsumers(r.Context(), *u.Namespace, products, envs, labels...)
			if err != nil {
				gatewayError(w, err)
				return
			}
			write(w, 200, map[string]any{"data": result})
			return
		}
	}
	result, err := s.Gateways.AccessView(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token"), id)
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}

func (s Server) collect(w http.ResponseWriter, r *http.Request, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	var id string
	if !ok || json.Unmarshal(v["id"], &id) != nil {
		gatewayError(w, business.Forbidden)
		return
	}
	key, err := s.Gateways.Collect(r.Context(), u, id)
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{"updateAccessRequest": map[string]string{"credential": key}}})
}

func (s Server) review(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok {
		gatewayError(w, business.Forbidden)
		return
	}
	token := r.Header.Get("X-Forwarded-Access-Token")
	field := "id"
	if doc == "498abc" {
		field = "prodEnvId"
	}
	var req data.Approval
	if json.Unmarshal(v[field], &req.ID) != nil || req.ID == "" {
		validation(w, field, "Missing identifier")
		return
	}
	if doc == "427398" {
		if json.Unmarshal(v["controls"], &req.Controls) != nil || json.Unmarshal(v["labels"], &req.Labels) != nil {
			validation(w, "variables", "Missing controls or labels")
			return
		}
		if err := s.Gateways.Approve(r.Context(), u, token, req); err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"updateAccessRequest": data.Ref{ID: req.ID}}})
		return
	}
	if err := s.Gateways.CanReadAccess(r.Context(), u, token); err != nil {
		gatewayError(w, err)
		return
	}
	if doc == "498abc" {
		targets, err := s.Gateways.Targets(r.Context(), *u.Namespace, req.ID)
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"allGatewayServicesByNamespace": targets}})
		return
	}
	result, err := s.Directory.ReviewDetails(r.Context(), *u.Namespace, req.ID, doc)
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}

func (s Server) consumer(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	var id, env string
	token := r.Header.Get("X-Forwarded-Access-Token")
	if doc == "1f4e73" || doc == "b7df46" || doc == "4f77cd" {
		if err := s.Gateways.CanReview(r.Context(), u, token); err != nil {
			gatewayError(w, err)
			return
		}
		field := "consumerId"
		if doc == "4f77cd" {
			field = "serviceAccessId"
		}
		if json.Unmarshal(v[field], &id) != nil || json.Unmarshal(v["prodEnvId"], &env) != nil {
			validation(w, "id", "Invalid identifier")
			return
		}
		if doc == "1f4e73" {
			if err := s.Gateways.UpdateControls(r.Context(), *u.Namespace, id, env, string(v["controls"])); err != nil {
				gatewayError(w, err)
				return
			}
			write(w, 200, map[string]any{"data": map[string]bool{"updateConsumerAccess": true}})
			return
		}
		result, err := s.Gateways.ClientDetails(r.Context(), *u.Namespace, id, env, doc == "4f77cd")
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": result})
		return
	}
	if doc != "386f4b" && (json.Unmarshal(v["consumerId"], &id) != nil || id == "") {
		validation(w, "consumerId", "Invalid consumer")
		return
	}
	if doc == "6fb067" || doc == "5deac5" {
		if json.Unmarshal(v["prodEnvId"], &env) != nil || env == "" {
			validation(w, "prodEnvId", "Invalid environment")
			return
		}
		grant := doc == "6fb067"
		if err := s.Gateways.ChangeGrant(r.Context(), u, token, id, env, grant, v["controls"]); err != nil {
			gatewayError(w, err)
			return
		}
		op := "grantAccessToConsumer"
		if !grant {
			op = "revokeAccessFromConsumer"
		}
		write(w, 200, map[string]any{"data": map[string]bool{op: true}})
		return
	}
	if err := s.Gateways.CanReadAccess(r.Context(), u, token); err != nil {
		gatewayError(w, err)
		return
	}
	var result json.RawMessage
	var err error
	if doc == "386f4b" {
		var ns string
		if json.Unmarshal(v["namespace"], &ns) != nil || ns != *u.Namespace {
			gatewayError(w, business.Forbidden)
			return
		}
		result, err = s.Directory.GrantOptions(r.Context(), ns)
	} else {
		result, err = s.Directory.Consumer(r.Context(), *u.Namespace, id)
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}

func (s Server) labels(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	authorize := s.Gateways.CanReview
	if doc == "1e1a46" {
		authorize = s.Gateways.CanReadAccess
	}
	if err := authorize(r.Context(), u, subjectToken(r)); err != nil {
		gatewayError(w, err)
		return
	}
	if doc == "1e1a46" {
		groups, err := s.Directory.LabelGroups(r.Context(), *u.Namespace)
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"allConsumerGroupLabels": groups}})
		return
	}
	var id string
	var labels []data.Label
	if json.Unmarshal(v["consumerId"], &id) != nil || json.Unmarshal(v["labels"], &labels) != nil || labels == nil {
		validation(w, "labels", "Invalid consumer labels")
		return
	}
	seen := map[string]bool{}
	for _, l := range labels {
		// The unused group selector is submitted alongside the edits.
		if l.Group == "" && l.Values != nil && len(l.Values) == 0 {
			continue
		}
		if l.Group == "" || seen[l.Group] || l.Values == nil {
			validation(w, "labels", "Invalid label group")
			return
		}
		seen[l.Group] = true
	}
	if err := s.Directory.SaveLabels(r.Context(), *u.Namespace, id, labels); err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": map[string]bool{"saveConsumerLabels": true}})
}

func (s Server) consumerActions(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	if err := s.Gateways.CanReview(r.Context(), u, subjectToken(r)); err != nil {
		gatewayError(w, err)
		return
	}
	key := "id"
	if doc == "b33498" {
		key = "username"
	}
	var id string
	if json.Unmarshal(v[key], &id) != nil || id == "" {
		validation(w, key, "Missing identifier")
		return
	}
	var err error
	result := map[string]any{}
	switch doc {
	case "b33498":
		err = s.Gateways.Link(r.Context(), *u.Namespace, id)
		result["linkConsumerToNamespace"] = true
	case "59b528":
		err = s.Gateways.Revoke(r.Context(), *u.Namespace, id, false)
		result["revokeAllConsumerAccess"] = true
	case "6cad1c":
		err = s.Gateways.Revoke(r.Context(), *u.Namespace, id, true)
		result["updateAccessRequest"] = data.Ref{ID: id}
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": result})
}

func (s Server) personalCredential(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	var id string
	if !ok || u.UserID == "" || json.Unmarshal(v["id"], &id) != nil || id == "" {
		gatewayError(w, business.Forbidden)
		return
	}
	if doc == "da4627" || doc == "e81b92" {
		var err error
		if doc == "da4627" {
			err = s.Gateways.CancelAccess(r.Context(), u.UserID, id)
		} else if u.Namespace != nil {
			err = s.Gateways.DeleteAccount(r.Context(), subjectToken(r), *u.Namespace, id, os.Getenv("GWA_PROD_ENV_SLUG"))
		} else {
			err = business.Forbidden
		}
		if err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"deleteServiceAccess": data.Ref{ID: id}}})
		return
	}
	if doc == "72b5db" {
		if err := s.Directory.CancelRequest(r.Context(), u.UserID, id); err != nil {
			gatewayError(w, business.Forbidden)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"deleteAccessRequest": data.Ref{ID: id}}})
		return
	}
	credential, err := s.Gateways.Rotate(r.Context(), u.UserID, id)
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{"regenerateCredentials": map[string]string{"credential": credential}}})
}
