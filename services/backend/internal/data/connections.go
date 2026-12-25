package data

import (
	"context"

	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/url"
	"os"
	"strings"
	"time"
)

type Connection struct {
	Caller                                              Identity `json:"-"`
	ClientID, ServiceID, PolicyVersion, Environment     string
	IsApproved, IsActive                                *bool
	RequesterDetails, ClientResources, ServiceResources map[string]any
}
type ConnectionResult struct {
	Email  string `json:"-"`
	ID     string `json:"id"`
	Result string `json:"result"`
	Status int    `json:"status"`
}

var ErrClientOrg = errors.New("Only client subsystems can create connection requests for their own organization")
var ErrUnrelated = errors.New("Organization not related to this connection request")
var ErrPending = errors.New("A pending connection request is rejected by deleting it (DELETE /organizations/{org}/connections/{id})")
var ErrConnection = errors.New("Connection request not found")

func (s *Store) Connections(ctx context.Context, org string) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_build_object('id',c.id::text,'clientId',c."clientId",'serviceId',c."serviceId",'isActive',c."isActive",'isApproved',c."isApproved",'policyVersion',c."policyVersion",'environment',c.environment,'requesterDetails',c."requesterDetails"::json,'clientResources',c."clientResources"::json,'serviceResources',c."serviceResources"::json,'proposedConfiguration',c."proposedConfiguration"::json,'lifecycleIntent',c."lifecycleIntent"::json,'provisionerStatus',c."provisionerStatus"::json,'clientOrganization',a.name,'serviceOrganization',b.name) order by c.id),'[]')
from "ConnectionRequest" c join "Organization" a on a.id=c."clientOrganization" join "Organization" b on b.id=c."serviceOrganization" where a.name=$1 or b.name=$1`, org).Scan(&out)
	return out, err
}
func (s *Store) DeleteConnection(ctx context.Context, org, id string) error {
	var email, serviceID, subject string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var client, service, state string
		var active, approved bool
		err := tx.QueryRow(ctx, `select a.name,b.name,c."isActive",c."isApproved",coalesce(c."provisionerStatus"::json->>'status',''),c."serviceId",coalesce(c."requesterDetails"::json#>>'{requester,email}','') from "ConnectionRequest" c join "Organization" a on a.id=c."clientOrganization" join "Organization" b on b.id=c."serviceOrganization" where c.id::text=$1 for update of c`, id).Scan(&client, &service, &active, &approved, &state, &serviceID, &email)
		if err != nil {
			return err
		}
		if client != org && service != org {
			return ErrUnrelated
		}
		if active || approved && state != "deprovisioned" {
			return ErrDependencies
		}
		subject = "Connection Request Rejected"
		if approved {
			subject = "Connection Revoked"
		}
		_, err = tx.Exec(ctx, `delete from "ConnectionRequest" where id::text=$1`, id)
		return err
	})
	if err == nil {
		Notify(ctx, email, subject+" - "+serviceID, "<p>"+subject+"</p>")
	}
	return err
}
func jsonObject(m map[string]any) string {
	if m == nil {
		return "{}"
	}
	b, _ := json.Marshal(m)
	return string(b)
}
func (s *Store) ChangeConnection(ctx context.Context, in Connection, approve bool) (ConnectionResult, error) {
	var out ConnectionResult
	var event map[string]any
	var action string
	out.Status = 200
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		slug := in.ClientID + "::" + in.ServiceID
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,0))`, slug); err != nil {
			return err
		}
		var active, approved bool
		var details, client, service map[string]any
		var policy, env string
		err := tx.QueryRow(ctx, `select id::text,"isActive","isApproved","policyVersion",environment,"requesterDetails"::json,"clientResources"::json,"serviceResources"::json from "ConnectionRequest" where slug=$1 for update`, slug).Scan(&out.ID, &active, &approved, &policy, &env, &details, &client, &service)
		if errors.Is(err, pgx.ErrNoRows) {
			if approve {
				return ErrConnection
			}
			if in.Environment == "" {
				return ErrFlow
			}
			switch in.PolicyVersion {
			case "SDX.R0.00":
				if in.RequesterDetails == nil {
					in.RequesterDetails = map[string]any{}
				}
				in.RequesterDetails["requester"] = map[string]string{"name": in.Caller.Name, "email": in.Caller.Email}
			case "SDX.R1.00":
				client, _ := in.RequesterDetails["client"].(map[string]any)
				integration, _ := client["integrationId"].(string)
				if integration == "" {
					return ErrClientOrg
				}
				var bound bool
				if err := tx.QueryRow(ctx, sdxMembers+`select exists(select from members m join "Subsystem" s on s.organization=m.id join "SubsystemIntegration" i on i.subsystem=s.id where m.class||'.'||m.member||'.'||s.name=$1 and i."integrationClientId"=$2 for share of i,s)`, in.ClientID, integration).Scan(&bound); err != nil {
					return err
				}
				if !bound {
					return ErrClientOrg
				}
			default:
				return ErrFlow
			}
			out.Result = "created"
			return tx.QueryRow(ctx, sdxMembers+`insert into "ConnectionRequest"(slug,"clientId","serviceId","clientOrganization","serviceOrganization","policyVersion",environment,"isApproved","isActive","requesterDetails","clientResources","serviceResources","lifecycleIntent","proposedConfiguration","provisionerStatus","createdAt_utc","updatedAt_utc")
 select $1,$2,$3,m.id,d.organization,$4,$5,false,coalesce($6,false),$7,$8,$9,'{}','{}','{}',now(),now()
 from members m join "Subsystem" s on m.id=s.organization cross join "OpenAPISpec" d
 where m.class||'.'||m.member||'.'||s.name=$2 and d.name=$3 and d.environment=$5 returning id::text`, slug, in.ClientID, in.ServiceID, in.PolicyVersion, in.Environment, in.IsActive, jsonObject(in.RequesterDetails), jsonObject(in.ClientResources), jsonObject(in.ServiceResources)).Scan(&out.ID)
		}
		if err != nil {
			return err
		}
		if in.PolicyVersion != "" && in.PolicyVersion != policy || in.Environment != "" && in.Environment != env {
			return ErrFlow
		}
		if in.RequesterDetails != nil || in.ClientResources != nil || in.ServiceResources != nil {
			return ErrFlow
		}
		if approve && !*in.IsApproved && !approved {
			return ErrPending
		}
		if requester, ok := details["requester"].(map[string]any); ok {
			out.Email, _ = requester["email"].(string)
		}
		nextActive, nextApproved := active, approved
		if approve {
			nextApproved = *in.IsApproved
		}
		if in.IsActive != nil {
			nextActive = *in.IsActive
		}
		if active == nextActive && approved == nextApproved {
			out.Result = "no-change"
			return nil
		}
		out.Result = "updated"
		var status map[string]any
		if active && approved != nextApproved || approved && active != nextActive || nextActive && nextApproved {
			action = "delete"
			operation, state := "deprovision", "deprovisioning"
			if nextApproved && nextActive {
				action = "apply"
				operation, state = "provision", "pending"
			}
			var operationID string
			if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&operationID); err != nil {
				return err
			}
			status = map[string]any{"operationId": operationID, "operation": operation, "status": state}
			event = map[string]any{"operationId": operationID, "clientId": in.ClientID, "serviceId": in.ServiceID, "environment": env, "policyVersion": policy, "isApproved": nextApproved, "isActive": nextActive, "clientResources": client, "serviceResources": service, "requesterDetails": details}
		}
		_, err = tx.Exec(ctx, `update "ConnectionRequest" set "isActive"=$2,"isApproved"=$3,"provisionerStatus"=$4,"updatedAt_utc"=now() where id::text=$1`, out.ID, nextActive, nextApproved, jsonObject(status))
		return err
	})
	if err == nil && event != nil {
		go s.dispatchConnection(out.ID, action, event)
	}
	return out, err
}
func (s *Store) dispatchConnection(id, action string, event map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var result struct{ Failed int }
	err := call(ctx, "POST", strings.TrimRight(os.Getenv("PROVISIONER_URL"), "/")+"/connections/"+url.PathEscape(id)+"?action="+action, "", event, &result)
	if err != nil || result.Failed != 0 {
		_, _ = s.Exec(ctx, `update "ConnectionRequest" set "provisionerStatus"=("provisionerStatus"::jsonb||'{"status":"failed","message":"Provisioner dispatch failed"}'::jsonb)::text where id::text=$1 and "provisionerStatus"::jsonb->>'operationId'=$2 and "provisionerStatus"::jsonb->>'status' in ('pending','deprovisioning')`, id, event["operationId"])
	}
}

// Lifecycle locks and validates both organizations and the approval before
// recording the operation. The provisioner only sees committed state.
func (s *Store) Lifecycle(ctx context.Context, org, id, action string) (ConnectionResult, error) {
	out := ConnectionResult{ID: id, Status: 200, Result: "updated"}
	var payload map[string]any
	var dispatch string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var active, approved bool
		var client, service, opID string
		var previous map[string]any
		err := tx.QueryRow(ctx, `select a.name,b.name,c."isActive",c."isApproved",gen_random_uuid()::text,c."provisionerStatus"::json,
 json_build_object('clientId',c."clientId",'serviceId',c."serviceId",'policyVersion',c."policyVersion",'environment',c.environment,'requesterDetails',c."requesterDetails"::json,'clientResources',c."clientResources"::json,'serviceResources',c."serviceResources"::json)
 from "ConnectionRequest" c join "Organization" a on a.id=c."clientOrganization" join "Organization" b on b.id=c."serviceOrganization" where c.id::text=$1 for update of c`, id).Scan(&client, &service, &active, &approved, &opID, &previous, &payload)
		if err != nil {
			return err
		}
		if org != client && org != service {
			return ErrUnrelated
		}
		if !approved {
			return ErrRequest
		}
		target := action == "activate"
		switch action {
		case "activate", "deactivate":
			if active == target {
				return ErrRequest
			}
		case "retry":
			if previous["status"] != "failed" {
				return ErrRequest
			}
			target = previous["operation"] == "provision"
		case "revoke":
			if !active && previous["status"] == "deprovisioned" {
				return nil
			}
			if previous["status"] == "deprovisioning" {
				return nil
			}
		default:
			return ErrRequest
		}
		operation, state := "deprovision", "deprovisioning"
		dispatch = "delete"
		if target {
			operation, state, dispatch = "provision", "pending", "apply"
		}
		payload["operationId"], payload["lifecycleAction"], payload["isActive"], payload["isApproved"] = opID, action, target, approved
		_, err = tx.Exec(ctx, `update "ConnectionRequest" set "isActive"=$2,"provisionerStatus"=$3,"lifecycleIntent"=$4,"updatedAt_utc"=now() where id::text=$1`, id, target, jsonObject(map[string]any{"operationId": opID, "operation": operation, "status": state}), jsonObject(map[string]any{"action": action, "operationId": opID, "phase": operation}))
		return err
	})
	if err != nil {
		return out, err
	}
	if dispatch != "" {
		go s.dispatchConnection(id, dispatch, payload)
	}
	if action == "revoke" {
		for i := 0; i < 100; i++ {
			err = s.DeleteConnection(ctx, org, id)
			if !errors.Is(err, ErrDependencies) {
				break
			}
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		if err == nil {
			out.Result = "deleted"
		}
	}
	return out, err
}
