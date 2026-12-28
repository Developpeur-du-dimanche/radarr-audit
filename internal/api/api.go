// Package api exposes the HTTP interface of the application.
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"radarr-audit/internal/download"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/settings"
	"radarr-audit/internal/store"
)

// Options holds the dependencies of the HTTP handler.
type Options struct {
	Web             fs.FS           // compiled frontend
	Done            <-chan struct{} // closed when the application stops
	Store           *store.Store
	Scanner         *scan.Scanner
	Analyzer        *scan.Analyzer
	Downloads       *download.Service
	Settings        *settings.Manager
	RadarrPublicURL *url.URL
	Log             *slog.Logger
	AuthUser        string // empty = no authentication
	AuthPassword    string
}

type server struct{ Options }

// New returns the root handler.
func New(opts Options) http.Handler {
	s := &server{opts}

	private := http.NewServeMux()
	private.HandleFunc("GET /api/scan", s.getScan)
	private.HandleFunc("POST /api/scan", s.startScan)
	private.HandleFunc("GET /api/scan/events", s.scanEvents)
	private.HandleFunc("GET /api/summary", s.getSummary)
	private.HandleFunc("GET /api/rules", s.getRules)
	private.HandleFunc("GET /api/movies", s.listMovies)
	private.HandleFunc("GET /api/movies/{id}", s.getMovie)
	private.HandleFunc("GET /api/movies/{id}/download", s.getMovieDownload)
	private.HandleFunc("POST /api/movies/{id}/search", s.startSearch)
	private.HandleFunc("POST /api/movies/{id}/grab", s.grab)
	private.HandleFunc("POST /api/movies/{id}/auto-search", s.autoSearch)
	private.HandleFunc("GET /api/actions", s.listActions)
	private.HandleFunc("POST /api/movies/{id}/exceptions", s.addException)
	private.HandleFunc("DELETE /api/movies/{id}/exceptions", s.removeException)
	private.HandleFunc("GET /api/batch", s.getBatch)
	private.HandleFunc("POST /api/batch", s.startBatch)
	private.HandleFunc("DELETE /api/batch", s.cancelBatch)
	private.HandleFunc("GET /api/settings", s.getSettings)
	private.HandleFunc("PUT /api/settings", s.saveSettings)
	private.HandleFunc("POST /api/settings/preview", s.previewSettings)
	private.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		s.writeError(w, http.StatusNotFound, "route inconnue")
	})
	private.Handle("/", s.static())

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", s.health) // no auth: used by Docker
	root.Handle("/", s.requireAuth(private))

	// CSRF: refuses cross-origin browser requests other than GET and HEAD.
	return http.NewCrossOriginProtection().Handler(root)
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	if s.AuthUser == "" {
		return next
	}
	// Hashing gives equal lengths, which the constant-time comparison needs.
	wantUser, wantPassword := sha256.Sum256([]byte(s.AuthUser)), sha256.Sum256([]byte(s.AuthPassword))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		gotUser, gotPassword := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(password))
		if subtle.ConstantTimeCompare(gotUser[:], wantUser[:])&
			subtle.ConstantTimeCompare(gotPassword[:], wantPassword[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="radarr-audit", charset="UTF-8"`)
			s.writeError(w, http.StatusUnauthorized, "authentification requise")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		s.Log.Error("base inaccessible", "erreur", err)
		s.writeError(w, http.StatusServiceUnavailable, "base inaccessible")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type progressDTO struct {
	ID        int64      `json:"id"`
	StartedAt time.Time  `json:"startedAt"`
	Phase     scan.Phase `json:"phase"`
	Done      int        `json:"done"`
	Total     int        `json:"total"`
}

type scanDTO struct {
	ID            int64             `json:"id"`
	StartedAt     time.Time         `json:"startedAt"`
	FinishedAt    *time.Time        `json:"finishedAt"`
	Error         string            `json:"error,omitempty"`
	RadarrVersion string            `json:"radarrVersion,omitempty"`
	HistoryMode   store.HistoryMode `json:"historyMode,omitempty"`
	Movies        int               `json:"movies"`
	MovieFiles    int               `json:"movieFiles"`
	HistoryEvents int               `json:"historyEvents"`
}

type scanStateDTO struct {
	Current     *progressDTO `json:"current"`     // null when idle
	LastSuccess *scanDTO     `json:"lastSuccess"` // the data being displayed
	LastFailure *scanDTO     `json:"lastFailure"` // only if newer than lastSuccess
	Activity    activityDTO  `json:"activity"`
}

func toProgressDTO(p scan.Progress) *progressDTO {
	return &progressDTO{ID: p.ScanID, StartedAt: p.StartedAt.UTC(), Phase: p.Phase, Done: p.Done, Total: p.Total}
}

func toScanDTO(sc *store.Scan) *scanDTO {
	if sc == nil {
		return nil
	}
	return &scanDTO{ID: sc.ID, StartedAt: sc.StartedAt, FinishedAt: sc.FinishedAt, Error: sc.Error,
		RadarrVersion: sc.RadarrVersion, HistoryMode: sc.HistoryMode,
		Movies: sc.Movies, MovieFiles: sc.MovieFiles, HistoryEvents: sc.HistoryEvents}
}

func (s *server) scanState(ctx context.Context) (scanStateDTO, error) {
	var out scanStateDTO
	// Read before the database: a scan ending in between is then still reported.
	if p := s.Scanner.Current(); p != nil {
		out.Current = toProgressDTO(*p)
	}
	var err error
	if out.Activity, err = s.activity(ctx); err != nil {
		return out, err
	}
	success, err := s.Store.LastScan(ctx, store.ScanSucceeded)
	if err != nil {
		return out, err
	}
	failure, err := s.Store.LastScan(ctx, store.ScanFailed)
	if err != nil {
		return out, err
	}
	if success != nil && failure != nil && failure.ID < success.ID {
		failure = nil
	}
	out.LastSuccess, out.LastFailure = toScanDTO(success), toScanDTO(failure)
	return out, nil
}

func (s *server) getScan(w http.ResponseWriter, r *http.Request) {
	out, err := s.scanState(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, out)
}

// startScan answers 202 for a new scan, 200 with the running one otherwise.
// ?full=true reads the whole history again.
func (s *server) startScan(w http.ResponseWriter, r *http.Request) {
	progress, started, err := s.Scanner.Start(r.Context(), r.URL.Query().Get("full") == "true")
	if err != nil {
		s.internalError(w, err)
		return
	}
	code := http.StatusOK
	if started {
		code = http.StatusAccepted
	}
	s.writeJSON(w, code, toProgressDTO(progress))
}

func (s *server) internalError(w http.ResponseWriter, err error) {
	s.Log.Error("erreur interne", "erreur", err)
	s.writeError(w, http.StatusInternalServerError, "erreur interne, voir les logs")
}

func (s *server) writeError(w http.ResponseWriter, code int, message string) {
	s.writeJSON(w, code, map[string]string{"error": message})
}

func (s *server) writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.Log.Debug("réponse interrompue", "erreur", err)
	}
}
