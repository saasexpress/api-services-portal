package controllers

import (
	"encoding/json"
	"net/http"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

func (s Server) consumerLegacy(w http.ResponseWriter, r *http.Request, id string, v map[string]json.RawMessage) {
	user, ok := s.user(r)
	if !ok || user.UserID == "" {
		gatewayError(w, business.Forbidden)
		return
	}
	ctx, token := r.Context(), subjectToken(r)
	read := func(key string) string { var value string; _ = json.Unmarshal(v[key], &value); return value }
	if id == "b680e8" {
		var c data.ClientControls
		if json.Unmarshal(v["controls"], &c) != nil {
			validation(w, "controls", "Expected a certificate or JWKS URL")
			return
		}
		if err := s.Gateways.UpdateJWT(ctx, user.UserID, read("id"), c); err != nil {
			gatewayError(w, err)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{"updateServiceAccessCredential": nil}})
		return
	}
	if err := s.Gateways.CanReview(ctx, user, token); err != nil {
		gatewayError(w, err)
		return
	}
	ns := *user.Namespace
	var err error
	out := map[string]any{}
	switch id {
	case "3f49e7":
		var c data.ManagedClient
		c, err = s.Directory.ConsumerAuth(ctx, ns, read("prodEnvId"), read("consumerUsername"))
		if err == nil {
			out["consumerScopesAndRoles"], err = s.Gateways.KC.ClientAuthorization(ctx, c)
		}
	case "8d4dec":
		var grant *bool
		var env struct{ AppID string }
		raw, e := s.Directory.Owned(ctx, ns, read("prodEnvId"))
		if e != nil || json.Unmarshal(raw, &env) != nil || env.AppID == "" || read("group") != env.AppID || json.Unmarshal(v["grant"], &grant) != nil || grant == nil {
			gatewayError(w, business.Forbidden)
			return
		}
		err = s.Gateways.ChangeGrant(ctx, user, token, read("consumerId"), read("prodEnvId"), *grant, nil)
		out["updateConsumerGroupMembership"] = *grant
	case "7073cc", "e373a8", "e5f972":
		op := map[string]string{"7073cc": "updateGatewayConsumerPlugin", "e373a8": "deleteGatewayConsumerPlugin", "e5f972": "createGatewayConsumerPlugin"}[id]
		consumer, pluginID := read("id"), read("pluginExtForeignKey")
		if id == "e373a8" {
			consumer = read("consumerId")
		}
		if consumer == "" || (id == "e5f972") != (pluginID == "") {
			validation(w, "id", "Invalid plugin identifier")
			return
		}
		var plugin *data.Control
		if id != "e373a8" && (json.Unmarshal([]byte(read("controls")), &plugin) != nil || plugin == nil) {
			validation(w, "controls", "Invalid plugin")
			return
		}
		err = s.Gateways.ChangePlugin(ctx, ns, consumer, pluginID, plugin)
		out[op] = data.Ref{ID: consumer}
	default:
		unavailable(w, r)
		return
	}
	if err != nil {
		gatewayError(w, err)
		return
	}
	write(w, 200, map[string]any{"data": out})
}
