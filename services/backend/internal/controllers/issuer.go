package controllers

import (
	"encoding/json"
	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"net/http"
)

var issuerOps = map[string]string{
	"681d06": "allCredentialIssuersByNamespace",
	"16c14e": "allCredentialIssuersByNamespace", "351991": "updateCredentialIssuer", "999380": "deleteCredentialIssuer",
	"274a66": "allCredentialIssuersByNamespace", "958751": "allCredentialIssuersByNamespace", "835d9a": "allCredentialIssuersByNamespace", "a7c98d": "sharedIdPs", "f8e05c": "OwnedCredentialIssuer", "03e7f2": "OwnedCredentialIssuer", "e0d6fa": "createCredentialIssuer", "a7198b": "createCredentialIssuer", "7d372d": "updateCredentialIssuer", "e5cd89": "updateCredentialIssuer", "19eaf3": "deleteCredentialIssuer",
}

func (s Server) issuer(w http.ResponseWriter, r *http.Request, doc string, v map[string]json.RawMessage) {
	u, ok := s.user(r)
	if !ok || u.Namespace == nil {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx, ns, token := r.Context(), *u.Namespace, r.Header.Get("X-Forwarded-Access-Token")
	var err error
	if doc == "958751" || doc == "835d9a" {
		err = s.Gateways.Manage(ctx, token, ns)
	} else {
		err = s.Gateways.IssuerAdmin(ctx, token, ns)
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	var id, flow, profile string
	root := issuerOps[doc]
	if doc == "835d9a" || root == "OwnedCredentialIssuer" || root == "updateCredentialIssuer" || root == "deleteCredentialIssuer" {
		if json.Unmarshal(v["id"], &id) != nil || id == "" {
			validation(w, "id", "Invalid ID")
			return
		}
	}
	var result any
	switch root {
	case "createCredentialIssuer", "updateCredentialIssuer":
		var fields map[string]json.RawMessage
		if json.Unmarshal(v["data"], &fields) != nil {
			validation(w, "data", "Invalid input")
			return
		}
		var parent struct{ Connect struct{ ID string } }
		if p, ok := fields["inheritFrom"]; ok && string(p) != "null" {
			if id != "" || json.Unmarshal(p, &parent) != nil || parent.Connect.ID == "" {
				gatewayError(w, business.Forbidden)
				return
			}
			delete(fields, "inheritFrom")
		}
		raw, _ := json.Marshal(fields)
		var d map[string]string
		if json.Unmarshal(raw, &d) != nil || parent.Connect.ID == "" && business.ValidateIssuer(d, id != "") != nil {
			validation(w, "data", "Invalid or unsupported issuer")
			return
		}
		delete(d, "isShared")
		delete(d, "parentID")
		delete(d, "profileClient")
		if parent.Connect.ID != "" {
			id, err = s.Gateways.CreateShared(ctx, ns, u.UserID, parent.Connect.ID, false, d)
		} else {
			id, err = s.Directory.SaveIssuer(ctx, ns, u.UserID, id, d)
		}
		result = map[string]string{"id": id}
		if doc == "351991" {
			result = map[string]string{"id": id, "name": d["name"]}
		}
	case "deleteCredentialIssuer":
		var name string
		name, err = s.Directory.DeleteIssuer(ctx, ns, id)
		result = map[string]string{"name": name}
		if doc == "999380" {
			result = map[string]string{"id": id}
		}
	default:
		if doc == "958751" {
			json.Unmarshal(v["flow"], &flow)
		}
		json.Unmarshal(v["profileName"], &profile)
		var rows []map[string]any
		rows, err = s.Directory.Issuers(ctx, ns, id, flow, root == "sharedIdPs")
		for j, row := range rows {
			raw, _ := row["environmentDetails"].(string)
			details, e := business.MaskDetails(raw, root == "sharedIdPs", profile)
			if e != nil {
				err = e
				break
			}
			row["environmentDetails"] = details
			switch doc {
			case "835d9a":
				rows[j] = map[string]any{"environmentDetails": details}
			case "958751", "a7c98d":
				rows[j] = map[string]any{"id": row["id"], "name": row["name"], "environmentDetails": details}
			case "16c14e":
				delete(row, "environments")
				delete(row, "inheritFrom")
				if o, ok := row["owner"].(map[string]any); ok {
					delete(o, "username")
					delete(o, "id")
				}
			case "681d06", "274a66":
				if doc == "681d06" {
					if parent, ok := row["inheritFrom"].(map[string]any); ok {
						if text, ok := parent["environmentDetails"].(string); ok {
							masked, e := business.MaskDetails(text, false, "")
							if e != nil {
								err = e
								break
							}
							row["inheritFrom"] = map[string]any{"environmentDetails": masked}
						} else {
							row["inheritFrom"] = nil
						}
					}
				}
				delete(row, "environments")
				if o, ok := row["owner"].(map[string]any); ok {
					delete(o, "id")
					delete(o, "providerUsername")
				}
			default:
				delete(row, "inheritFrom")
				if doc == "03e7f2" {
					delete(row, "clientMappers")
				}
				if o, ok := row["owner"].(map[string]any); ok {
					delete(o, "username")
				}
			}
		}
		if root == "OwnedCredentialIssuer" {
			if len(rows) == 1 {
				result = rows[0]
			}
		} else {
			result = rows
		}
	}
	if err != nil {
		write(w, 200, map[string]any{"errors": []map[string]string{{"message": "Unable to process authorization profile"}}})
		return
	}
	write(w, 200, map[string]any{"data": map[string]any{root: result}})
}
