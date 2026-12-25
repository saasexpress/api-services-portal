package data

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type AccessRequest struct {
	Name, Requestor, ApplicationID, ProductEnvironmentID, Controls string
	AdditionalDetails                                              *string
	AcceptLegal                                                    *bool
}

var ErrRequest = errors.New("application unavailable, terms missing or access already requested")
var ErrFlow = errors.New("unsupported authorization flow")

// Submit serializes requests for the same application. Acceptance and the
// pending request commit together, without provisioning credentials.
func (s *Store) Submit(ctx context.Context, req AccessRequest) (string, *string, error) {
	var id string
	var agreed *string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var flow string
		var legal *string

		err := tx.QueryRow(ctx, `select e.flow,l.reference,u."legalsAgreed"
 from "Application" a join "User" u on a.owner=u.id
 join "Environment" e on e.id::text=$3 join "Product" p on p.id=e.product
 left join "Legal" l on l.id=e.legal
 where a.id::text=$2 and u.id::text=$1 and e.active and p.dataset is not null
 and (e."credentialIssuer" is null or e.flow='client-credentials') for update of a,u,e`, req.Requestor, req.ApplicationID, req.ProductEnvironmentID).Scan(&flow, &legal, &agreed)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		if flow != "kong-api-key-acl" && flow != "kong-api-key-only" && flow != "client-credentials" {
			return ErrFlow
		}
		if legal != nil {
			var records []map[string]any
			if agreed != nil && json.Unmarshal([]byte(*agreed), &records) != nil {
				return ErrRequest
			}
			accepted := false
			for _, v := range records {
				if v["reference"] == *legal {
					accepted = true
				}
			}
			if !accepted {
				if req.AcceptLegal == nil || !*req.AcceptLegal {
					return ErrRequest
				}
				records = append(records, map[string]any{"reference": *legal, "agreedTimestamp": time.Now().UTC().Format(time.RFC3339Nano)})
				raw, err := json.Marshal(records)
				if err != nil {
					return err
				}
				value := string(raw)
				agreed = &value
				if _, err = tx.Exec(ctx, `update "User" set "legalsAgreed"=$2 where id::text=$1`, req.Requestor, value); err != nil {
					return err
				}
			}
		}
		err = tx.QueryRow(ctx, `insert into "AccessRequest"(name,requestor,application,"productEnvironment",controls,"additionalDetails","isApproved","isIssued","isComplete","createdBy","updatedBy","createdAt_utc","updatedAt_utc")
 select $4,a.owner,a.id,e.id,$5,$6,false,false,false,a.owner,a.owner,now(),now()
 from "Application" a join "Environment" e on e.id::text=$3
 where a.id::text=$2 and a.owner::text=$1
 and not exists(select from "AccessRequest" r where r.application=a.id and r."productEnvironment"=e.id and not r."isComplete")
 and not exists(select from "ServiceAccess" sa where sa.application=a.id and sa."productEnvironment"=e.id)
 and not exists(select from "GatewayConsumer" c where c."customId"=e."appId"||'-'||a."appId")
 returning id::text`, req.Requestor, req.ApplicationID, req.ProductEnvironmentID, req.Name, req.Controls, req.AdditionalDetails).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequest
		}
		if err != nil {
			return err
		}
		return accessEvent(ctx, tx, id, "request", "{actor} requested access to {product} ({environment})")
	})
	return id, agreed, err
}
