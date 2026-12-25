package feeder

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type record = map[string]any
type Server struct {
	dst, dir, kong, ckan, prom string
	logging                    bool
	client                     *http.Client
	mu                         sync.Mutex
}

func New() (*Server, error) {
	s := &Server{
		dst:    strings.TrimRight(os.Getenv("DESTINATION_URL"), "/"),
		dir:    os.Getenv("WORKING_PATH"),
		kong:   os.Getenv("KONG_ADMIN_URL"),
		ckan:   strings.TrimRight(os.Getenv("CKAN_URL"), "/"),
		prom:   strings.TrimRight(os.Getenv("PROM_URL"), "/"),
		client: &http.Client{Timeout: 60 * time.Second},
	}
	if s.dst == "" || s.dir == "" {
		return nil, errors.New("DESTINATION_URL and WORKING_PATH are required")
	}
	switch strings.ToLower(os.Getenv("LOG_FEEDS")) {
	case "yes", "on", "true":
		s.logging = true
	}
	return s, os.MkdirAll(s.dir, 0700)
}

var errMissing = errors.New("record not found")

func (s *Server) request(ctx context.Context, method, endpoint string, in, out any) error {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return errMissing
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s returned %d", method, req.URL.Path, res.StatusCode)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func hash(source string, r record) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(r)
	r["extRecordHash"] = fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))))
	r["extSource"] = source
}

type entry struct {
	Source  string `json:"source"`
	URL     string `json:"url"`
	Payload record `json:"payload"`
}

func (s *Server) send(ctx context.Context, method, path string, r record, source string) error {
	if s.logging && source != "" {
		f, err := os.OpenFile(filepath.Join(s.dir, "feeds.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(entry{source, path, r})
		f.Close()
		if err != nil {
			return err
		}
	}
	var err error
	for i := 0; i < 3; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		if err = s.request(ctx, method, s.dst+path, r, nil); err == nil {
			return nil
		}
	}
	return err
}

var entity = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func (s *Server) replay(ctx context.Context, source string) error {
	f, err := os.Open(filepath.Join(s.dir, "feeds.log"))
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	dec := json.NewDecoder(io.LimitReader(f, info.Size()))
	for {
		var e entry
		if err = dec.Decode(&e); err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if e.Source == "" {
			e.Source, _ = e.Payload["extSource"].(string)
		}
		if source != "" && source != e.Source {
			continue
		}
		if !strings.HasPrefix(e.URL, "/feed/") || !entity.MatchString(strings.TrimPrefix(e.URL, "/feed/")) {
			return errors.New("invalid replay path")
		}
		if err = s.send(ctx, "PUT", e.URL, e.Payload, ""); err != nil {
			return err
		}
	}
}

func (s *Server) push(r *http.Request) error {
	file, _, err := r.FormFile("yaml")
	if err != nil {
		return err
	}
	defer file.Close()
	var items []entry
	dec := yaml.NewDecoder(file)
	for {
		var item struct {
			Entity string
			Record record
		}
		if err = dec.Decode(&item); err == io.EOF {
			break
		}
		if err != nil || !entity.MatchString(item.Entity) || item.Record == nil {
			return errors.New("invalid feed document")
		}
		items = append(items, entry{URL: "/feed/" + item.Entity, Payload: item.Record})
	}
	if len(items) == 0 {
		return errors.New("empty feed")
	}
	if content, _, err := r.FormFile("content"); err == nil {
		defer content.Close()
		data, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		items[0].Payload["content"] = string(data)
	} else if err != http.ErrMissingFile {
		return err
	}
	for _, e := range items {
		if err = s.send(r.Context(), "PUT", e.URL, e.Payload, ""); err != nil {
			return err
		}
	}
	return nil
}

func state(w http.ResponseWriter, status int, v string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(record{"state": v})
}

func background(job func() error) {
	if err := job(); err != nil {
		log.Printf("feed failed: %v", err)
	}
}

func (s *Server) Handler(ctx context.Context) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up") })
	m.HandleFunc("POST /push", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		if err := s.push(r); err != nil {
			state(w, 400, "failed")
			return
		}
		state(w, 200, "pushed")
	})
	replay := func(w http.ResponseWriter, r *http.Request) {
		src := r.PathValue("source")
		go background(func() error { return s.replay(ctx, src) })
		state(w, 200, "processing")
	}
	m.HandleFunc("GET /replay", replay)
	m.HandleFunc("GET /replay/{$}", replay)
	m.HandleFunc("GET /replay/{source}", replay)
	run := func(w http.ResponseWriter, r *http.Request) {
		src := r.PathValue("source")
		switch src {
		case "kong", "ckan", "ckan_org", "prometheus":
		default:
			state(w, 400, "failed")
			return
		}
		go background(func() error { return s.run(ctx, src, "", "", 5) })
		state(w, 200, "processing")
	}
	m.HandleFunc("GET /sync/{source}", run)
	m.HandleFunc("GET /sync/{source}/{$}", run)
	m.HandleFunc("PUT /forceSync/{source}/{scope}/{key}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.run(r.Context(), r.PathValue("source"), r.PathValue("scope"), r.PathValue("key"), 5); err != nil {
			log.Print(err)
			state(w, 400, "failed")
			return
		}
		state(w, 200, "synced")
	})
	return m
}

func (s *Server) run(ctx context.Context, source, scope, key string, days int) error {
	switch source + "/" + scope {
	case "kong/", "kong/namespace", "kong/consumer":
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.syncKong(ctx, scope, key)
	case "ckan/", "ckan/dataset":
		return s.datasets(ctx, key)
	case "ckan_org/":
		return s.organizations(ctx)
	case "prometheus/":
		return s.metrics(ctx, days)
	}
	return errors.New("unsupported source or scope")
}

func (s *Server) Schedule(ctx context.Context) {
	for _, j := range []struct {
		src           string
		minutes, days int
	}{{"prometheus", 120, 1}, {"prometheus", 1445, 5}, {"kong", 60, 0}, {"ckan", 1470, 0}, {"ckan_org", 1440, 0}} {
		go func() {
			ticker := time.NewTicker(time.Duration(j.minutes) * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					background(func() error { return s.run(ctx, j.src, "", "", j.days) })
				}
			}
		}()
	}
}
