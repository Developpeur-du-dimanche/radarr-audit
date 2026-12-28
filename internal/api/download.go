package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/download"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

const (
	maxActions  = 200
	maxBodySize = 16 << 10
)

type actionDTO struct {
	ID         int64              `json:"id"`
	MovieID    int                `json:"movieId"`
	MovieTitle string             `json:"movieTitle"`
	Kind       store.ActionKind   `json:"kind"`
	State      store.ActionState  `json:"state"`
	Active     bool               `json:"active"`
	Message    string             `json:"message,omitempty"`
	CreatedAt  time.Time          `json:"createdAt"`
	UpdatedAt  time.Time          `json:"updatedAt"`
	Release    string             `json:"release,omitempty"`
	Quality    string             `json:"quality,omitempty"`
	SizeBytes  int64              `json:"sizeBytes,omitempty"`
	Indexer    string             `json:"indexer,omitempty"`
	Progress   float64            `json:"progress"`
	Before     *store.FileSummary `json:"before"`
	After      *store.FileSummary `json:"after"`
}

func toActionDTO(a store.Action) actionDTO {
	return actionDTO{ID: a.ID, MovieID: a.MovieID, MovieTitle: a.MovieTitle, Kind: a.Kind, State: a.State, Active: !a.State.Final(),
		Message: a.Message, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, Release: a.Release, Quality: a.Quality,
		SizeBytes: a.SizeBytes, Indexer: a.Indexer, Progress: a.Progress, Before: a.Before, After: a.After}
}

// releaseDTO never contains the guid nor any URL: they may hold a passkey.
type releaseDTO struct {
	ID            string       `json:"id"` // opaque
	Title         string       `json:"title"`
	Quality       string       `json:"quality"`
	SizeBytes     int64        `json:"sizeBytes"`
	SizeChange    *float64     `json:"sizeChange"` // 0.4 = 40 % larger than the current file
	Score         int          `json:"score"`
	CustomFormats []string     `json:"customFormats"`
	Languages     []string     `json:"languages"`
	Indexer       string       `json:"indexer"`
	Protocol      string       `json:"protocol"`
	Seeders       *int         `json:"seeders"`
	Leechers      *int         `json:"leechers"`
	AgeHours      float64      `json:"ageHours"`
	Rejections    []string     `json:"rejections"` // empty = accepted by Radarr
	Rejected      bool         `json:"rejected"`
	Selectable    bool         `json:"selectable"`
	Recommended   bool         `json:"recommended"`
	Fixes         []findingDTO `json:"fixes"`
	Introduces    []findingDTO `json:"introduces"`
	Unsure        []findingDTO `json:"unsure"`
	Notes         []string     `json:"notes"`
}

type searchDTO struct {
	Running   bool         `json:"running"`
	Error     string       `json:"error,omitempty"`
	StartedAt time.Time    `json:"startedAt"`
	ExpiresAt time.Time    `json:"expiresAt"`
	Releases  []releaseDTO `json:"releases"`
}

type movieDownloadDTO struct {
	Search *searchDTO `json:"search"` // null = none, or expired
	Action *actionDTO `json:"action"` // last one, active or not
	// InQueue is null when the Radarr queue cannot be read.
	InQueue *bool `json:"inQueue"`
}

func toFindingDTOs(in []audit.Finding) []findingDTO {
	out := make([]findingDTO, 0, len(in))
	for _, f := range in {
		out = append(out, toFindingDTO(f))
	}
	return out
}

func toReleaseDTO(c download.Candidate, currentSize int64) releaseDTO {
	r := c.Release
	out := releaseDTO{ID: c.ID, Title: r.Title, Quality: r.Quality.Quality.Name, SizeBytes: r.Size, Score: r.CustomFormatScore,
		CustomFormats: []string{}, Languages: []string{}, Indexer: r.Indexer, Protocol: r.Protocol, Seeders: r.Seeders,
		Leechers: r.Leechers, AgeHours: r.AgeHours, Rejections: []string{}, Rejected: r.Rejected, Selectable: c.Selectable,
		Recommended: c.Selectable && c.Comparison.Recommended(), Fixes: toFindingDTOs(c.Comparison.Fixes),
		Introduces: toFindingDTOs(c.Comparison.Introduces), Unsure: toFindingDTOs(c.Comparison.Unsure),
		Notes: append([]string{}, c.Comparison.Notes...)}
	if currentSize > 0 && r.Size > 0 {
		change := float64(r.Size)/float64(currentSize) - 1
		out.SizeChange = &change
	}
	for _, f := range r.CustomFormats {
		out.CustomFormats = append(out.CustomFormats, f.Name)
	}
	for _, l := range r.Languages {
		out.Languages = append(out.Languages, l.Name)
	}
	for _, m := range r.Rejections {
		out.Rejections = append(out.Rejections, string(m))
	}
	return out
}

// readBody answers the request itself and returns false on error.
func (s *server) readBody(w http.ResponseWriter, r *http.Request, body any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodySize))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(body); err != nil {
		s.writeError(w, http.StatusBadRequest, "requête invalide")
		return false
	}
	return true
}

func (s *server) movieID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "identifiant de film invalide")
	}
	return id, err == nil
}

func (s *server) getMovieDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := s.movieID(w, r)
	if !ok {
		return
	}
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	report := a.Find(id)
	if report == nil {
		s.downloadError(w, download.ErrUnknownMovie)
		return
	}
	var out movieDownloadDTO
	action, err := s.Store.LastAction(r.Context(), id)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if action != nil {
		dto := toActionDTO(*action)
		out.Action = &dto
	}
	if queued, err := s.Downloads.InQueue(r.Context(), id); err == nil {
		out.InQueue = &queued
	} else {
		s.Log.Debug("file de Radarr illisible", "erreur", err)
	}
	if found := s.Downloads.SearchState(id); found != nil {
		out.Search = &searchDTO{Running: found.Running, StartedAt: found.StartedAt.UTC(), ExpiresAt: found.ExpiresAt.UTC(), Releases: []releaseDTO{}}
		if found.Err != nil {
			out.Search.Error = found.Err.Error()
		}
		var size int64
		if report.File != nil {
			size = report.File.SizeBytes
		}
		for _, c := range found.Candidates {
			out.Search.Releases = append(out.Search.Releases, toReleaseDTO(c, size))
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *server) startSearch(w http.ResponseWriter, r *http.Request) {
	id, ok := s.movieID(w, r)
	if !ok {
		return
	}
	if err := s.Downloads.StartSearch(r.Context(), id); err != nil {
		s.downloadError(w, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]bool{"running": true})
}

func (s *server) grab(w http.ResponseWriter, r *http.Request) {
	id, ok := s.movieID(w, r)
	if !ok {
		return
	}
	var body struct {
		ReleaseID      string `json:"releaseId"`
		AcceptRejected bool   `json:"acceptRejected"`
	}
	if !s.readBody(w, r, &body) {
		return
	}
	if body.ReleaseID == "" {
		s.writeError(w, http.StatusBadRequest, "requête invalide")
		return
	}
	action, err := s.Downloads.Grab(r.Context(), id, body.ReleaseID, body.AcceptRejected)
	s.writeAction(w, action, err)
}

func (s *server) autoSearch(w http.ResponseWriter, r *http.Request) {
	id, ok := s.movieID(w, r)
	if !ok {
		return
	}
	action, err := s.Downloads.AutoSearch(r.Context(), id)
	s.writeAction(w, action, err)
}

func (s *server) writeAction(w http.ResponseWriter, action store.Action, err error) {
	if err != nil {
		s.downloadError(w, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, toActionDTO(action))
}

var downloadErrors = []struct {
	err  error
	code int
}{
	{download.ErrUnknownMovie, http.StatusNotFound},
	{download.ErrBusy, http.StatusConflict},
	{download.ErrQueued, http.StatusConflict},
	{download.ErrExpired, http.StatusGone},
	{download.ErrWrongMovie, http.StatusUnprocessableEntity},
	{download.ErrRejected, http.StatusUnprocessableEntity},
	{download.ErrIndexer, http.StatusBadGateway},
	{download.ErrTooManySearches, http.StatusTooManyRequests},
	{download.ErrQueueUnavailable, http.StatusBadGateway},
	{download.ErrBatchSize, http.StatusBadRequest},
	{download.ErrBatchRunning, http.StatusConflict},
	{download.ErrStopping, http.StatusServiceUnavailable},
}

func (s *server) downloadError(w http.ResponseWriter, err error) {
	for _, known := range downloadErrors {
		if errors.Is(err, known.err) {
			s.writeError(w, known.code, known.err.Error())
			return
		}
	}
	var status *radarr.StatusError
	if errors.As(err, &status) || errors.Is(err, radarr.ErrNotSent) {
		s.writeError(w, http.StatusBadGateway, "Radarr n'a pas accepté la demande : "+err.Error())
		return
	}
	s.internalError(w, err)
}

func (s *server) listActions(w http.ResponseWriter, r *http.Request) {
	actions, err := s.Store.RecentActions(r.Context(), maxActions)
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]actionDTO, 0, len(actions))
	for _, a := range actions {
		out = append(out, toActionDTO(a))
	}
	s.writeJSON(w, http.StatusOK, out)
}

// activityDTO lets every page show the running downloads, and reload when
// something changed.
type activityDTO struct {
	Revision int                       `json:"revision"`
	Movies   map[int]store.ActionState `json:"movies"` // active actions
}

func (s *server) activity(ctx context.Context) (activityDTO, error) {
	// Read before the database: a later change then gives a new revision.
	out := activityDTO{Revision: s.Downloads.Revision(), Movies: map[int]store.ActionState{}}
	active, err := s.Store.ActiveActions(ctx)
	for _, a := range active {
		out.Movies[a.MovieID] = a.State
	}
	return out, err
}
