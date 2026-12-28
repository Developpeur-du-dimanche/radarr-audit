// Package radarrtest is a fake Radarr serving JSON fixtures, for tests and for
// local development. Downloads are simulated, see Step.
package radarrtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

// APIKey is the only key the fake server accepts.
const APIKey = "fake-api-key" // #nosec G101 -- not a real credential

type object = map[string]any

// Server implements http.Handler.
type Server struct {
	mux *http.ServeMux

	mu       sync.Mutex
	fixtures map[string][]object
	requests []string
	failing  map[string]int
	sim      simulation

	// SearchDelay slows interactive searches down. Set it before serving.
	SearchDelay time.Duration
}

// New loads the fixtures from dir (testdata/radarr).
func New(dir string) (*Server, error) {
	s := &Server{mux: http.NewServeMux(), fixtures: map[string][]object{}, failing: map[string]int{}}
	for _, name := range []string{"movie", "moviefile", "qualityprofile", "tag", "history"} {
		raw, err := os.ReadFile(filepath.Join(dir, name+".json")) // #nosec G304 -- development tool
		if err != nil {
			return nil, err
		}
		var items []object
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		s.fixtures[name] = items
	}
	s.mux.HandleFunc("GET /api/v3/system/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, object{"appName": "Radarr", "version": "6.0.4.10291"})
	})
	s.mux.HandleFunc("GET /api/v3/movie", s.list("movie", nil))
	s.mux.HandleFunc("GET /api/v3/qualityprofile", s.list("qualityprofile", nil))
	s.mux.HandleFunc("GET /api/v3/tag", s.list("tag", nil))
	s.mux.HandleFunc("GET /api/v3/moviefile", s.list("moviefile", func(r *http.Request, o object) bool {
		return slices.Contains(r.URL.Query()["movieId"], strconv.Itoa(number(o["movieId"])))
	}))
	s.mux.HandleFunc("GET /api/v3/history", s.history)
	s.mux.HandleFunc("GET /api/v3/history/since", s.list("history", func(r *http.Request, o object) bool {
		since, err := time.Parse(time.RFC3339, r.URL.Query().Get("date"))
		return err == nil && !date(o).Before(since)
	}))
	s.routeDownloads()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	code := s.failing[r.URL.Path]
	s.mu.Unlock()
	switch {
	case r.Header.Get("X-Api-Key") != APIKey:
		w.WriteHeader(http.StatusUnauthorized)
	case code != 0:
		w.WriteHeader(code)
	default:
		s.mux.ServeHTTP(w, r)
	}
}

// Requests returns every request received, as "METHOD /uri".
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Fail makes path answer with code. 0 restores it.
func (s *Server) Fail(path string, code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failing[path] = code
}

// Edit replaces a fixture, e.g. Edit("history", func(items) items).
func (s *Server) Edit(name string, fn func([]map[string]any) []map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fixtures[name] = fn(slices.Clone(s.fixtures[name]))
}

func (s *Server) items(name string) []object {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fixtures[name]
}

func (s *Server) list(name string, keep func(*http.Request, object) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := []object{}
		for _, item := range s.items(name) {
			if keep == nil || keep(r, item) {
				out = append(out, item)
			}
		}
		writeJSON(w, out)
	}
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, errPage := strconv.Atoi(query.Get("page"))
	size, errSize := strconv.Atoi(query.Get("pageSize"))
	if errPage != nil || errSize != nil || page < 1 || size < 1 ||
		query.Get("sortKey") != "date" || query.Get("sortDirection") != "ascending" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	items := slices.Clone(s.items("history"))
	slices.SortStableFunc(items, func(a, b object) int { return date(a).Compare(date(b)) })
	start := min((page-1)*size, len(items))
	writeJSON(w, object{
		"page": page, "pageSize": size, "sortKey": "date", "sortDirection": "ascending",
		"totalRecords": len(items), "records": items[start:min(start+size, len(items))],
	})
}

func number(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func date(o object) time.Time {
	raw, _ := o["date"].(string)
	t, _ := time.Parse(time.RFC3339, raw)
	return t
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
