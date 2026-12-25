package controllers

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

var issuerArrays = []string{"availableScopes", "resourceScopes", "clientRoles", "clientMappers", "environmentDetails"}

func issuerExport(row map[string]any) (map[string]any, error) {
	result := map[string]any{}
	for k, v := range row {
		if v == nil || k == "id" || k == "environments" {
			continue
		}
		if k == "owner" {
			owner, _ := v.(map[string]any)
			result[k] = owner["email"]
			continue
		}
		if slices.Contains(issuerArrays, k) {
			raw, _ := v.(string)
			if k == "environmentDetails" {
				var err error
				raw, err = business.MaskDetails(raw, false, "")
				if err != nil {
					return nil, err
				}
			}
			var items []any
			if err := json.Unmarshal([]byte(raw), &items); err != nil {
				return nil, err
			}
			result[k] = items
		} else {
			result[k] = v
		}
	}
	return result, nil
}
func (s Server) issuerAPI(w http.ResponseWriter, r *http.Request) {
	ns, token, ctx := r.PathValue("gateway"), subjectToken(r), r.Context()
	if token == "" {
		write(w, 401, map[string]string{"code": "credentials_required"})
		return
	}
	get := r.Method == "GET" || r.Method == "HEAD"
	var err error
	if get {
		err = s.Gateways.Manage(ctx, token, ns)
	} else {
		err = s.Gateways.IssuerAdmin(ctx, token, ns)
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	rows, err := s.Directory.Issuers(ctx, ns, "", "", false)
	if err != nil {
		failed(w)
		return
	}
	if get {
		out := []map[string]any{}
		for _, row := range rows {
			record, err := issuerExport(row)
			if err != nil {
				failed(w)
				return
			}
			out = append(out, record)
		}
		write(w, 200, out)
		return
	}
	name := r.PathValue("name")
	input := map[string]string{}
	if r.Method == "PUT" {
		body, err := readRecord(w, r)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(body, &fields) != nil {
			validation(w, "body", "Invalid issuer")
			return
		}
		for k, v := range fields {
			if slices.Contains(issuerArrays, k) {
				var a []any
				if json.Unmarshal(v, &a) != nil {
					validation(w, k, "Expected array")
					return
				}
				input[k] = string(v)
			} else if k == "isShared" {
				if string(v) != "false" && string(v) != "true" {
					validation(w, k, "Expected boolean")
					return
				}
				input[k] = string(v)
			} else {
				var value string
				if json.Unmarshal(v, &value) != nil {
					validation(w, k, "Invalid issuer field")
					return
				}
				input[k] = value
			}
		}
		if input["gatewayId"] != "" && input["gatewayId"] != ns || input["namespace"] != "" && input["namespace"] != ns {
			gatewayError(w, business.Forbidden)
			return
		}
		if input["isShared"] == "true" && input["inheritFrom"] != "" {
			validation(w, "inheritFrom", "Shared providers cannot inherit")
			return
		}
		if input["inheritFrom"] == "" && business.ValidateIssuer(input, false) != nil {
			validation(w, "body", "Invalid or unsupported issuer")
			return
		}
		name = input["name"]
	}
	var id string
	for _, row := range rows {
		if row["name"] == name {
			id, _ = row["id"].(string)
			break
		}
	}
	result := "updated"
	if r.Method == "DELETE" {
		if id == "" {
			validation(w, "name", "Issuer not found")
			return
		}
		_, err = s.Directory.DeleteIssuer(ctx, ns, id)
		result = "deleted"
	} else {
		if id == "" {
			result = "created"
		}
		uid := ""
		if r.Header.Get("Authorization") == "" {
			if user, ok := s.user(r); ok {
				uid = user.UserID
			}
		}
		if uid == "" && s.Auth != nil {
			if user, e := s.Auth.Verify(ctx, token); e == nil {
				uid, _ = s.Directory.IssuerOwner(ctx, user.Username)
			}
		}
		delete(input, "parentID")
		delete(input, "profileClient")
		if input["inheritFrom"] != "" {
			if id != "" {
				for _, row := range rows {
					parent, _ := row["inheritFrom"].(map[string]any)
					if row["id"] == id && parent["name"] == input["inheritFrom"] && row["flow"] == input["flow"] && row["clientAuthenticator"] == input["clientAuthenticator"] {
						write(w, 200, map[string]any{"id": id, "status": 200, "result": "unchanged", "childResults": []any{}})
						return
					}
				}
				unavailable(w, r)
				return
			}
			id, err = s.Gateways.CreateShared(ctx, ns, uid, input["inheritFrom"], true, input)
		} else {
			if input["isShared"] == "true" && id == "" {
				same, e := s.Directory.SameSharedIssuer(ctx, input)
				if e != nil {
					failed(w)
					return
				}
				if same {
					write(w, 200, map[string]any{"status": 200, "result": "unchanged", "childResults": []any{}})
					return
				}
			}
			id, err = s.Directory.SaveIssuer(ctx, ns, uid, id, input)
		}
	}
	if err != nil {
		validation(w, "body", "Unable to apply issuer")
		return
	}
	write(w, 200, map[string]any{"id": id, "result": result, "status": 200, "childResults": []any{}})
}
