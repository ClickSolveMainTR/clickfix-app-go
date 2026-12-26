// Package meilitest is a small in-memory Meilisearch for tests: it stores
// documents and answers searches with the filters this app writes. Words are
// not matched: a search returns every document its filter lets through.
package meilitest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
)

// Server is a running fake.
type Server struct {
	mu      sync.Mutex
	url     string
	indexes map[string]map[string]map[string]any
	// OnUpsert, when set, runs before documents are stored.
	OnUpsert func()
	// Fail makes every write task end as failed.
	Fail bool
}

// New starts a server that stops with the test.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{indexes: map[string]map[string]map[string]any{}}
	h := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(h.Close)
	s.url = h.URL
	return s
}

// Config points a searchengine.Client to the server.
func (s *Server) Config() config.SearchConfig {
	return config.SearchConfig{Enabled: true, Driver: "meilisearch", MeiliHost: s.url, IndexPrefix: "t"}
}

// Doc returns a stored document, nil when there is none.
func (s *Server) Doc(spec, id string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.indexes["t_"+spec][id]
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	path := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if path[0] == "tasks" {
		status := "succeeded"
		if s.Fail {
			status = "failed"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": 1, "status": status})
		return
	}
	action := strings.Join(path[min(2, len(path)):], "/")
	if action == "documents" && s.OnUpsert != nil {
		s.OnUpsert()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := map[string]map[string]any{}
	if len(path) > 1 {
		if s.indexes[path[1]] == nil {
			s.indexes[path[1]] = index
		}
		index = s.indexes[path[1]]
	}
	switch action {
	case "documents":
		var docs []map[string]any
		_ = json.NewDecoder(r.Body).Decode(&docs)
		for _, d := range docs {
			id, _ := d["id"].(string)
			index[id] = d
		}
	case "documents/delete-batch":
		var ids []string
		_ = json.NewDecoder(r.Body).Decode(&ids)
		for _, id := range ids {
			delete(index, id)
		}
	case "search":
		var q struct {
			Filter string `json:"filter"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		hits := []map[string]any{}
		for _, d := range index {
			if passes(q.Filter, d) {
				hits = append(hits, d)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"hits": hits})
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"taskUid": 1, "status": "enqueued"})
}

var filter = regexp.MustCompile(`^organization_id = (\d+)(?: AND labels IN \[(.*)\])?$`)

// passes applies OrgFilter and LabelFilter; any other filter lets nothing through.
func passes(expr string, doc map[string]any) bool {
	if expr == "" {
		return true
	}
	m := filter.FindStringSubmatch(expr)
	if m == nil {
		return false
	}
	org, _ := doc["organization_id"].(float64)
	if strconv.FormatInt(int64(org), 10) != m[1] {
		return false
	}
	if !strings.Contains(expr, "labels") {
		return true
	}
	labels, _ := doc["labels"].([]any)
	return slices.ContainsFunc(labels, func(l any) bool {
		name, _ := l.(string)
		return slices.Contains(strings.Split(m[2], ", "), strconv.Quote(name))
	})
}
