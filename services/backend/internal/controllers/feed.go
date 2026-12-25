package controllers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/saasexpress/api-services-portal/services/backend/internal/data"
)

// FeedHandler is only mounted on the private ingestion listener.
func FeedHandler(store *data.Store) http.Handler {
	mux := http.NewServeMux()
	for _, entity := range []string{"GatewayRoute", "GatewayService"} {
		mux.HandleFunc("GET /feed/"+entity+"/namespace/{namespace}", func(w http.ResponseWriter, r *http.Request) {
			rows, err := store.GatewayRecords(r.Context(), entity, r.PathValue("namespace"))
			if err != nil {
				failed(w)
				return
			}
			write(w, 200, rows)
		})
		mux.HandleFunc("DELETE /feed/"+entity+"/{key}", func(w http.ResponseWriter, r *http.Request) {
			if err := store.DeleteGatewayRecord(r.Context(), entity, r.PathValue("key")); err != nil {
				failed(w)
				return
			}
			write(w, 200, map[string]string{"result": "deleted"})
		})
	}
	mux.HandleFunc("PUT /feed/{entity}", func(w http.ResponseWriter, r *http.Request) {
		body, err := readRecord(w, r)
		if err != nil {
			http.Error(w, "invalid record", 400)
			return
		}
		err = store.Feed(r.Context(), r.PathValue("entity"), body)
		if errors.Is(err, data.ErrEntity) {
			unavailable(w, r)
			return
		}
		if err != nil {
			log.Printf("feed %s: %v", r.PathValue("entity"), err)
			write(w, 400, map[string]string{"result": "error"})
			return
		}
		write(w, 200, map[string]any{"status": 200, "result": "success"})
	})
	mux.HandleFunc("GET /feed/Task/ref/{ref}", func(w http.ResponseWriter, r *http.Request) {
		rows, err := store.Task(r.Context(), r.PathValue("ref"))
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, rows)
	})
	mux.HandleFunc("GET /feed/GatewayConsumer/username/{name}", func(w http.ResponseWriter, r *http.Request) {
		rows, err := store.FeedConsumer(r.Context(), r.PathValue("name"))
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, rows)
	})
	mux.HandleFunc("DELETE /feed/ServiceAccess/{name}", func(w http.ResponseWriter, r *http.Request) {
		tag, err := store.Exec(r.Context(), `delete from "ServiceAccess" where name=$1 and application in (select id from "Application" where "appId" like 'sdx:%')`, r.PathValue("name"))
		if err != nil {
			failed(w)
			return
		}
		if tag.RowsAffected() == 0 {
			http.NotFound(w, r)
			return
		}
		write(w, 200, map[string]any{"result": "deleted", "status": 200})
	})
	return mux
}

func readRecord(w http.ResponseWriter, r *http.Request) (json.RawMessage, error) {
	var record json.RawMessage
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&record)
	return record, err
}
