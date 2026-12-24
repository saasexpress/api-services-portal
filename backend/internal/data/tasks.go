package data

import (
	"context"
	"encoding/json"
	"html"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Store) Task(ctx context.Context, ref string) (json.RawMessage, error) {
	var rows json.RawMessage
	err := s.QueryRow(ctx, `select coalesce(json_agg(json_build_object('ref',ref,'title',title,'type',type,'status',status,'jsonBlob',"jsonBlob"::json)),'[]') from "Task" where ref=$1`, ref).Scan(&rows)
	return rows, err
}

func (s *Store) SaveTask(ctx context.Context, raw json.RawMessage) error {
	var task struct {
		Ref, Title, Type, Status string
		JsonBlob                 json.RawMessage
	}
	if json.Unmarshal(raw, &task) != nil || task.Ref == "" || len(task.JsonBlob) == 0 {
		return ErrRequest
	}
	var old string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,1))`, task.Ref); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select coalesce((select status from "Task" where ref=$1),'')`, task.Ref).Scan(&old); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into "Task"(ref,title,type,status,"jsonBlob","createdAt_utc","updatedAt_utc") values($1,$2,$3,$4,$5,now(),now())
 on conflict(ref) do update set title=excluded.title,type=excluded.type,status=excluded.status,"jsonBlob"=excluded."jsonBlob","updatedAt_utc"=now()`, task.Ref, task.Title, task.Type, task.Status, string(task.JsonBlob))
		return err
	})
	if err != nil {
		return err
	}
	id, ok := strings.CutPrefix(task.Ref, "css-onboarding:")
	if !ok || old == task.Status {
		return nil
	}
	var blob struct {
		Request struct {
			ClientID        string
			Requester       struct{ DisplayName, Email string }
			ResourceServers []struct{ Services []struct{ Name string } }
		}
	}
	if json.Unmarshal(task.JsonBlob, &blob) != nil {
		return nil
	}
	req := blob.Request
	user := req.Requester
	if task.Status == "pending" && old == "" {
		first, _, _ := strings.Cut(strings.TrimSpace(user.DisplayName), " ")
		Notify(ctx, user.Email, "Your CSS request "+id+": P2P onboarding needed", "<p>Hi "+html.EscapeString(first)+",</p><p>Please complete Peer-to-Peer (P2P) onboarding for "+html.EscapeString(id)+". A P2P operator will contact you.</p>")
		services := []string{}
		for _, server := range req.ResourceServers {
			for _, service := range server.Services {
				services = append(services, service.Name)
			}
		}
		Notify(ctx, os.Getenv("APS_ONBOARDING_EMAIL"), "P2P onboarding needed: "+req.ClientID+", CSS request "+id, "<p>Create a JSM onboarding ticket on behalf of the requestor</p><p>"+html.EscapeString(strings.Join([]string{user.DisplayName, user.Email, id, strings.Join(services, ", ")}, " · "))+"</p>")
	} else if task.Status == "processed" && old == "pending" {
		Notify(ctx, user.Email, "SDX onboarding complete - "+id, "<p>Your request for "+html.EscapeString(id)+" has been submitted for approval.</p>")
	}
	return nil
}
