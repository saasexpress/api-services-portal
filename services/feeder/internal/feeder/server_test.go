package feeder

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, h http.HandlerFunc) *Server {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	t.Setenv("WORKING_PATH", t.TempDir())
	t.Setenv("DESTINATION_URL", ts.URL)
	s, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPush(t *testing.T) {
	var paths []string
	var bodies []record
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		var v record
		json.NewDecoder(r.Body).Decode(&v)
		paths = append(paths, r.Method+" "+r.URL.Path)
		bodies = append(bodies, v)
	})
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	file, _ := form.CreateFormFile("yaml", "feed.yaml")
	io.WriteString(file, "entity: Legal\nrecord: {title: test}\n---\nentity: Dataset\nrecord: {name: api}\n")
	content, _ := form.CreateFormFile("content", "file")
	io.WriteString(content, "text")
	form.Close()
	r := httptest.NewRequest("POST", "/push", &buf)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	s.Handler(t.Context()).ServeHTTP(w, r)
	if w.Code != 200 || strings.Join(paths, ",") != "PUT /feed/Legal,PUT /feed/Dataset" ||
		bodies[0]["content"] != "text" ||
		bodies[1]["content"] != nil {
		t.Fatal(w.Code, paths, bodies)
	}
}

func TestKongUnionAndIncompleteFetch(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint(partial), func(t *testing.T) {
			var deleted []string
			writes := 0
			s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case "PUT":
					b, _ := io.ReadAll(r.Body)
					if bytes.Contains(b, []byte("sensitive")) {
						t.Error("leaked credential")
					}
					writes++
				case "DELETE":
					deleted = append(deleted, r.URL.Path)
				case "GET":
					switch r.URL.Path {
					case "/a/services":
						io.WriteString(w, `{"data":[{"id":"a"}],"next":"/more"}`)
					case "/a/more":
						io.WriteString(w, `{"data":[{"id":"c"}]}`)
					case "/a/plugins":
						io.WriteString(
							w,
							`{"data":[{"id":"x","service":{"id":"a"},"config":{"password":"sensitive"}}]}`,
						)
					case "/b/services":
						if partial {
							w.WriteHeader(503)
							return
						}
						io.WriteString(w, `{"data":[{"id":"b"}]}`)
					case "/feed/GatewayService/namespace/team":
						io.WriteString(
							w,
							`[{"extForeignKey":"a"},{"extForeignKey":"b"},{"extForeignKey":"c"},{"extForeignKey":"gone"}]`,
						)
					case "/feed/GatewayRoute/namespace/team":
						io.WriteString(w, "[]")
					default:
						io.WriteString(w, `{"data":[]}`)
					}
				}
			})
			s.kong = s.dst + "/a," + s.dst + "/b"
			s.logging = true
			err := s.syncKong(t.Context(), "namespace", "team")
			if partial {
				if err == nil || len(deleted) != 0 || writes != 2 {
					t.Fatal(err, deleted, writes)
				}
			} else if err != nil || strings.Join(deleted, ",") != "/feed/GatewayService/gone" || writes != 3 {
				t.Fatal(err, deleted, writes)
			}
			raw, err := os.ReadFile(filepath.Join(s.dir, "feeds.log"))
			if err != nil || bytes.Contains(raw, []byte("sensitive")) || !bytes.Contains(raw, []byte("****")) {
				t.Fatal("unsafe log", err)
			}
			before := writes
			if err = s.replay(t.Context(), "kong"); err != nil || writes != 2*before {
				t.Fatal("replay", err, writes)
			}
		})
	}
}

func TestOtherSources(t *testing.T) {
	hits := map[string]int{}
	s := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			var m record
			json.NewDecoder(r.Body).Decode(&m)
			hits[r.URL.Path]++
			switch r.URL.Path {
			case "/feed/Dataset":
				if !sameList(m["tags"], "api") {
					t.Error(m)
				}
			case "/feed/Organization":
				if len(list(m["orgUnits"])) != 1 {
					t.Error(m)
				}
			case "/feed/Metric":
				if len(list(m["values"])) != 1 {
					t.Error(m)
				}
			}
			return
		}
		switch r.URL.Path {
		case "/api/action/package_show":
			io.WriteString(w, `{"result":{"tags":[{"name":"api"}]}}`)
		case "/api/3/action/organization_list":
			if r.URL.Query().Get("offset") == "0" {
				io.WriteString(w, `{"result":["org","unit"]}`)
			} else {
				io.WriteString(w, `{"result":[]}`)
			}
		case "/api/3/action/organization_show":
			if r.URL.Query().Get("id") == "org" {
				io.WriteString(w, `{"result":{"name":"org"}}`)
			} else {
				io.WriteString(w, `{"result":{"name":"unit","groups":[{"name":"org"}]}}`)
			}
		default:
			io.WriteString(w, `{"data":{"result":[{"metric":{},"value":[1,"2"]}]}}`)
		}
	})
	s.ckan = s.dst
	s.prom = s.dst
	ctx := t.Context()
	for _, err := range []error{s.datasets(ctx, "x"), s.organizations(ctx), s.metrics(ctx, 1)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if hits["/feed/Dataset"] != 1 || hits["/feed/Organization"] != 1 || hits["/feed/Metric"] != 7 {
		t.Fatal(hits)
	}
}

func sameList(v any, want string) bool { return len(list(v)) == 1 && list(v)[0] == want }
