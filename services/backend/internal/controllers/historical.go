package controllers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/mail"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// Each accepted document still needs a registered resolver. Projection is
// restricted to simple selections in the historical allowlist.
func projectFields(input any, fields ast.SelectionSet) any {
	if len(fields) == 0 || input == nil {
		return input
	}
	switch row := input.(type) {
	case []any:
		for i, value := range row {
			row[i] = projectFields(value, fields)
		}
		return row
	case map[string]any:
		out := map[string]any{}
		for _, selection := range fields {
			f, ok := selection.(*ast.Field)
			if !ok {
				continue
			}
			out[f.Alias] = projectFields(row[f.Name], f.SelectionSet)
		}
		return out
	}
	return nil
}

func (s Server) historical(w http.ResponseWriter, r *http.Request, id, query string, vars map[string]json.RawMessage) {
	user, ok := s.user(r)
	if !ok || user.UserID == "" {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx, token := r.Context(), subjectToken(r)
	var result any
	var err error
	var key string
	switch id {
	case "f201b4":
		var email string
		if json.Unmarshal(vars["email"], &email) != nil {
			validation(w, "email", "Expected email")
			return
		}
		address, e := mail.ParseAddress(email)
		if e != nil || address.Address != email {
			validation(w, "email", "Invalid email")
			return
		}
		err = s.Directory.UpdateEmail(ctx, user, email)
		result = map[string]any{"updateEmail": map[string]string{"email": email}}
	case "b2c257":
		result, err = s.Directory.LegacyList(ctx, "", user.UserID, "personal", user.ID, 0, 0)
	case "11eb04", "19e539", "ff7109", "647e6a", "b458fc", "e416ed", "26f198", "fabe95":
		if id == "19e539" && (json.Unmarshal(vars["appId"], &key) != nil || key == "") {
			validation(w, "appId", "Missing application ID")
			return
		}
		result, err = s.Directory.PersonalAccess(ctx, user.UserID, key, id == "ff7109")
	case "418bde", "4f8965", "e22f2c":
		if json.Unmarshal(vars["id"], &key) != nil || key == "" {
			validation(w, "id", "Missing product ID")
			return
		}
		result, err = s.Gateways.Application(ctx, user, token, "form", key, data.ApplicationInput{})
	default:
		if err = s.Gateways.CanReadAccess(ctx, user, token); err != nil {
			gatewayError(w, err)
			return
		}
		ns := *user.Namespace
		switch id {
		case "64bc12", "f5a769", "4dbd7b", "cb3a6c", "3a56c3", "1f3608":
			field := "serviceAccessId"
			if id == "3a56c3" || id == "f5a769" || id == "4dbd7b" {
				field = "consumerId"
			}
			if json.Unmarshal(vars[field], &key) != nil || key == "" {
				validation(w, field, "Missing identifier")
				return
			}
			if id != "f5a769" && id != "4dbd7b" {
				key, err = s.Directory.AccessConsumer(ctx, ns, key)
				if err != nil {
					gatewayError(w, business.Forbidden)
					return
				}
			}
			provider, username, e := s.Directory.ConsumerProvider(ctx, ns, key)
			if e != nil {
				gatewayError(w, business.Forbidden)
				return
			}
			var profile any = map[string]any{}
			if provider == "bceid-business" {
				profile, err = data.BusinessProfile(ctx, username)
			}
			result = map[string]any{"BusinessProfile": profile}
		case "d90843", "f1a699", "1cfabf":
			var ref string
			if json.Unmarshal(vars["id"], &key) != nil || key == "" || json.Unmarshal(vars["rid"], &ref) != nil || ref == "" {
				validation(w, "id", "Missing request identifier")
				return
			}
			record, e := s.Directory.ReviewRecord(ctx, ns, key)
			if e != nil {
				gatewayError(w, business.Forbidden)
				return
			}
			if id == "1cfabf" {
				access, _ := record["serviceAccess"].(map[string]any)
				consumer, _ := access["consumer"].(map[string]any)
				env, _ := record["productEnvironment"].(map[string]any)
				if consumer != nil {
					details, e := s.Gateways.ClientDetails(ctx, ns, consumer["id"].(string), env["id"].(string), false)
					if e != nil {
						gatewayError(w, e)
						return
					}
					plugins := details.(map[string]map[string]any)["getConsumerProdEnvAccess"]["plugins"]
					if rows, ok := plugins.([]map[string]any); ok {
						for _, row := range rows {
							row["extForeignKey"] = row["id"]
						}
					}
					consumer["plugins"] = plugins
				}
			}
			activities, e := s.Directory.LegacyList(ctx, ns, "", "activities", ref, 100, 0)
			var combined map[string]any
			if e != nil || json.Unmarshal(activities, &combined) != nil {
				failed(w)
				return
			}
			combined["AccessRequest"] = record
			result = combined
		case "adb2e7", "6109bf":
			result, err = s.Directory.LegacyList(ctx, ns, "", "services", "", 0, 0)
		case "02a1cb":
			first, skip := 20, 0
			if (vars["first"] != nil && json.Unmarshal(vars["first"], &first) != nil) || (vars["skip"] != nil && json.Unmarshal(vars["skip"], &skip) != nil) || first < 0 || skip < 0 {
				validation(w, "first", "Invalid pagination")
				return
			}
			result, err = s.Directory.LegacyList(ctx, ns, "", "activities", "", min(first, 100), skip)
		case "2fd4f6", "93b84d", "ead187", "600990", "ffe211":
			var f struct {
				Products, Environments []string
				Labels                 []data.LabelFilter
			}
			if filter := vars["filter"]; filter != nil {
				decoder := json.NewDecoder(bytes.NewReader(filter))
				decoder.DisallowUnknownFields()
				if decoder.Decode(&f) != nil {
					validation(w, "filter", "Unsupported consumer filter")
					return
				}
			}
			combined := map[string]json.RawMessage{}
			merge := func(b json.RawMessage, e error) error {
				if e != nil {
					return e
				}
				return json.Unmarshal(b, &combined)
			}
			err = merge(s.Directory.PendingRequests(ctx, ns, id == "ffe211"))
			if err == nil && id != "ead187" {
				err = merge(s.Directory.FilterConsumers(ctx, ns, f.Products, f.Environments, f.Labels...))
			}
			if err == nil && (id == "93b84d" || id == "ead187" || id == "2fd4f6") {
				err = merge(s.Directory.LegacyList(ctx, ns, "", "access", "", 200, 0))
			}
			result = combined
		case "6e5241", "5d889f", "c6990f", "c80a0c", "d3af35", "e4615f", "e5e2fa":
			result, err = s.Directory.PendingRequests(ctx, ns, id == "d3af35")
		case "a46069", "6fc494", "b1f8bc":
			if json.Unmarshal(vars["namespace"], &key) != nil || key != ns {
				gatewayError(w, business.Forbidden)
				return
			}
			result, err = s.Directory.GrantOptions(ctx, ns)
		case "680ee1", "7fb1c5", "e3eb85", "ed7ebd":
			field := "serviceAccessId"
			if id == "680ee1" {
				field = "consumerId"
			}
			if json.Unmarshal(vars[field], &key) != nil || key == "" {
				validation(w, field, "Missing ID")
				return
			}
			if field == "serviceAccessId" {
				key, err = s.Directory.AccessConsumer(ctx, ns, key)
			}
			if err == nil {
				result, err = s.Directory.Consumer(ctx, ns, key)
			}
		default:
			unavailable(w, r)
			return
		}
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil || len(doc.Operations) != 1 {
		failed(w)
		return
	}
	raw, err := json.Marshal(result)
	var row map[string]any
	if err != nil || json.Unmarshal(raw, &row) != nil {
		failed(w)
		return
	}
	write(w, 200, map[string]any{"data": projectFields(row, doc.Operations[0].SelectionSet)})
}
