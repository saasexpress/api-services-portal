package controllers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

func (s *Server) defaults(r *http.Request) (any, error) {
	q := r.URL.Query()
	in := M{}
	for _, k := range []string{"serviceId", "clientId", "policyVersion"} {
		if q.Get(k) == "" {
			return nil, bad(k + " is required")
		}
		in[k] = q.Get(k)
	}
	if _, err := s.get(r.Context(), "catalog/subsystems/"+esc(str(in["clientId"]))); err != nil {
		return nil, err
	}
	svc, err := s.service(r.Context(), str(in["serviceId"]))
	if err != nil {
		return nil, err
	}
	return s.baseline(r.Context(), str(in["policyVersion"]), svc)
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func connectionInput(r *http.Request) (M, error) {
	m, err := body(r)
	if err != nil {
		return nil, err
	}
	if str(m["clientId"]) == "" || str(m["serviceId"]) == "" {
		return nil, bad("clientId and serviceId are required")
	}
	for k, v := range m {
		switch k {
		case "clientId", "serviceId", "environment", "policyVersion":
			if _, ok := v.(string); !ok {
				return nil, bad("Invalid " + k)
			}
		case "isApproved", "isActive":
			if _, ok := v.(bool); !ok {
				return nil, bad("Invalid " + k)
			}
		case "operationId":
			if !uuidPattern.MatchString(str(v)) {
				return nil, bad("Invalid operationId")
			}
		case "lifecycleAction":
			if !slices.Contains([]string{"activate", "deactivate", "retry", "revoke"}, str(v)) {
				return nil, bad("Invalid lifecycleAction")
			}
		case "requesterDetails", "clientResources", "serviceResources":
		default:
			delete(m, k)
		}
	}
	return m, nil
}

func (s *Server) validate(r *http.Request) (any, error) {
	m, err := connectionInput(r)
	if err != nil {
		return nil, err
	}
	svc, err := s.service(r.Context(), str(m["serviceId"]))
	if err != nil {
		return nil, err
	}
	return M{"valid": true}, s.authorize(r.Context(), m, svc, "apply")
}

type resourceSet struct {
	Gateway   string `json:"_gateway_id"`
	Delete    string `json:"_delete_handling"`
	Documents []M
	Changes   any `json:"_changes"`
}

type outcome struct {
	phase   string
	Applied int  `json:"applied"`
	Failed  int  `json:"failed"`
	Skipped int  `json:"skipped"`
	Results []M  `json:"results"`
	Preview *[]M `json:"preview,omitempty"`
	Changes any  `json:"changes,omitempty"`
}

func action(r *http.Request) string {
	a := r.URL.Query().Get("action")
	if slices.Contains([]string{"apply", "delete", "diff", "preview"}, a) {
		return a
	}
	return ""
}

func (s *Server) pattern(r *http.Request) (any, error) {
	a := action(r)
	m, err := body(r)
	p := obj(m["parameters"])
	if err == nil && !has(m, "parameters") {
		p = M{}
	}
	if a == "" || err != nil || p == nil {
		return nil, bad("Expected action and parameters")
	}
	name := r.PathValue("name")
	set, err := s.buildPattern(r.Context(), name, p, a)
	if err != nil {
		return nil, err
	}
	result, err := s.process(r.Context(), []resourceSet{set}, str(p["environment"]), a)
	result.Changes = set.Changes
	if err == nil && a != "preview" {
		s.activity(
			r.Context(),
			"GatewayPattern",
			"update",
			"Gateway pattern "+name+" processed with action "+a,
			"org:"+str(p["organization"]),
			"namespace:"+set.Gateway,
			"",
			m,
			result,
		)
	}
	return result, err
}

func (s *Server) connection(r *http.Request) (any, error) {
	a := action(r)
	if a == "" {
		return nil, bad("Invalid action")
	}
	m, err := connectionInput(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	var service M
	if err = s.SDX.Do(ctx, "GET", "catalog/services/"+esc(str(m["serviceId"])), nil, &service); err != nil {
		return nil, err
	}
	org := str(obj(obj(service["subsystem"])["organization"])["name"])
	if org == "" {
		return nil, problem{404, "Service organization not found"}
	}
	write := a == "apply" || a == "delete"
	initial, final, op := "pending", "provisioned", "provision"
	if a == "delete" {
		initial, final, op = "deprovisioning", "deprovisioned", "deprovision"
	}
	if write {
		if err = s.status(ctx, m, initial, op, M{}); err != nil {
			return nil, err
		}
	}
	input := maps.Clone(m)
	delete(input, "operationId")
	delete(input, "lifecycleAction")
	var sets []resourceSet
	var result outcome
	sets, err = s.connectionPatterns(ctx, r.PathValue("id"), input, service, a)
	if err == nil {
		result, err = s.process(ctx, sets, str(m["environment"]), a)
	}
	if !write {
		return result, err
	}
	info := M{}
	if err != nil || result.Failed+result.Skipped > 0 {
		final = "failed"
	} else if a == "apply" {
		for _, v := range result.Results {
			if v["provider"] == "info" {
				maps.Copy(info, obj(v["details"]))
			}
		}
	}
	end, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	statusErr := s.status(end, m, final, op, info)
	msg := fmt.Sprintf("Connection %s → %s %s", m["clientId"], m["serviceId"], final)
	result.phase = a
	s.activity(
		end,
		"ConnectionRequest",
		"publish",
		msg,
		"org:"+org,
		"sdxClient:"+str(m["clientId"]),
		"sdxService:"+str(m["serviceId"]),
		m,
		result,
	)
	if err != nil {
		return nil, err
	}
	return result, statusErr
}

func (s *Server) status(ctx context.Context, m M, status, op string, info M) error {
	delete(info, "operationId")
	info["status"] = status
	info["operation"] = op
	info["message"] = "Connection " + status
	if id := m["operationId"]; id != nil {
		info["operationId"] = id
	}
	update := M{"clientId": m["clientId"], "serviceId": m["serviceId"], "provisionerStatus": info}
	var err error
	for i := range 3 {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(i) * 250 * time.Millisecond):
			}
		}
		err = s.Feed.Do(ctx, "PUT", "ConnectionRequest", update, nil)
		if err == nil {
			return nil
		}
		if code, ok := err.(data.Status); ok && code < 500 && code != 408 && code != 429 {
			break
		}
	}
	return err
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	v := hex.EncodeToString(b[:])
	return v[:8] + "-" + v[8:12] + "-" + v[12:16] + "-" + v[16:20] + "-" + v[20:]
}

func (s *Server) activity(ctx context.Context, kind, action, msg, f1, f2, f3 string, input M, out outcome) {
	result := "success"
	if out.Failed > 0 || strings.HasSuffix(msg, " failed") {
		result = "failed"
	}
	details := M{"input": input, "output": out.Results}
	if kind == "ConnectionRequest" {
		phase := out.phase
		details["lifecycle"] = M{"action": input["lifecycleAction"], "operationId": input["operationId"], "phase": phase}
	}
	blob, _ := json.Marshal(details)
	event := M{
		"id":         uuid(),
		"type":       kind,
		"action":     action,
		"result":     result,
		"name":       "N/A",
		"message":    msg,
		"refId":      "",
		"context":    M{"message": msg, "params": M{}},
		"blob":       []M{{"id": uuid(), "blob": string(blob)}},
		"filterKey1": f1,
		"filterKey2": f2,
		"filterKey3": f3,
	}
	if err := s.Feed.Do(ctx, "PUT", "Activity", event, nil); err != nil {
		log.Printf("activity publication: %v", err)
	}
}
