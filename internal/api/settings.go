package api

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/download"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/settings"
	"radarr-audit/internal/store"
)

type tagDTO struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type settingsDTO struct {
	Current  settings.Values `json:"current"`
	Defaults settings.Values `json:"defaults"`
	Rules    []ruleDTO       `json:"rules"`
	Tags     []tagDTO        `json:"tags"` // Radarr tags, as of the last scan
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	lib, err := s.Store.LoadLibrary(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := settingsDTO{Current: s.Settings.Current(), Defaults: settings.Defaults(), Tags: []tagDTO{}}
	for _, rule := range audit.Rules {
		out.Rules = append(out.Rules, ruleDTO{rule.ID, rule.Label, s.severity(rule), rule.DefaultSeverity})
	}
	for _, t := range lib.Tags {
		out.Tags = append(out.Tags, tagDTO(t))
	}
	slices.SortFunc(out.Tags, func(a, b tagDTO) int { return cmp.Compare(fold(a.Label), fold(b.Label)) })
	s.writeJSON(w, http.StatusOK, out)
}

func (s *server) readSettings(w http.ResponseWriter, r *http.Request) (v settings.Values, ok bool) {
	if !s.readBody(w, r, &v) {
		return v, false
	}
	if err := v.Validate(); err != nil {
		s.writeError(w, http.StatusUnprocessableEntity, err.Error())
		return v, false
	}
	return v, true
}

func (s *server) saveSettings(w http.ResponseWriter, r *http.Request) {
	values, ok := s.readSettings(w, r)
	if !ok {
		return
	}
	if err := s.Settings.Save(r.Context(), values); err != nil {
		s.internalError(w, err)
		return
	}
	s.Analyzer.SetSettings(values.Audit)
	s.Log.Info("réglages modifiés")
	s.writeJSON(w, http.StatusOK, values)
}

const maxExamples = 20

type changeDTO struct {
	ID    int           `json:"id"`
	Title string        `json:"title"`
	From  audit.Verdict `json:"from"`
	To    audit.Verdict `json:"to"`
}

type previewDTO struct {
	Before   []countDTO  `json:"before"` // movies by verdict
	After    []countDTO  `json:"after"`
	Changed  int         `json:"changed"`
	Examples []changeDTO `json:"examples"` // the first ones, by title
}

// previewSettings shows the effect of settings without saving them.
func (s *server) previewSettings(w http.ResponseWriter, r *http.Request) {
	values, ok := s.readSettings(w, r)
	if !ok {
		return
	}
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	reports, err := s.Analyzer.Preview(r.Context(), values.Audit)
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := previewDTO{Before: verdictCounts(a.Reports), After: verdictCounts(reports), Examples: []changeDTO{}}
	before := make(map[int]audit.Verdict, len(a.Reports))
	for _, rep := range a.Reports {
		before[rep.Movie.ID] = rep.Audit.Verdict
	}
	for _, rep := range reports {
		if old, known := before[rep.Movie.ID]; known && old != rep.Audit.Verdict {
			out.Examples = append(out.Examples, changeDTO{rep.Movie.ID, rep.Movie.Title, old, rep.Audit.Verdict})
		}
	}
	out.Changed = len(out.Examples)
	slices.SortFunc(out.Examples, func(a, b changeDTO) int { return cmp.Or(cmp.Compare(fold(a.Title), fold(b.Title)), a.ID-b.ID) })
	out.Examples = out.Examples[:min(maxExamples, len(out.Examples))]
	s.writeJSON(w, http.StatusOK, out)
}

func verdictCounts(reports []scan.Report) []countDTO {
	counts := map[audit.Verdict]int{}
	for _, rep := range reports {
		counts[rep.Audit.Verdict]++
	}
	out := make([]countDTO, 0, len(audit.Verdicts))
	for _, v := range audit.Verdicts {
		out = append(out, countDTO{string(v), counts[v]})
	}
	return out
}

// exceptionTarget reads the movie and the rule ("" = the whole movie).
func (s *server) exceptionTarget(w http.ResponseWriter, r *http.Request) (id int, rule string, ok bool) {
	if id, ok = s.movieID(w, r); !ok {
		return id, "", false
	}
	rule = r.URL.Query().Get("rule")
	if rule != "" && !knownValues["rule"](rule) {
		s.writeError(w, http.StatusBadRequest, "règle inconnue")
		return id, "", false
	}
	return id, rule, true
}

func (s *server) addException(w http.ResponseWriter, r *http.Request) {
	id, rule, ok := s.exceptionTarget(w, r)
	if !ok {
		return
	}
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	report := a.Find(id)
	if report == nil || report.File == nil {
		s.writeError(w, http.StatusNotFound, "ce film n'a pas de fichier")
		return
	}
	if err := s.Store.SaveException(r.Context(), store.Exception{MovieID: id, MovieFileID: report.File.ID, Rule: rule}); err != nil {
		s.internalError(w, err)
		return
	}
	s.Analyzer.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeException(w http.ResponseWriter, r *http.Request) {
	id, rule, ok := s.exceptionTarget(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteException(r.Context(), id, rule); err != nil {
		s.internalError(w, err)
		return
	}
	s.Analyzer.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}

type batchItemDTO struct {
	MovieID    int                  `json:"movieId"`
	MovieTitle string               `json:"movieTitle"`
	Status     download.BatchStatus `json:"status"`
	Message    string               `json:"message,omitempty"`
}

type batchDTO struct {
	MaxMovies    int            `json:"maxMovies"`
	DelaySeconds int            `json:"delaySeconds"`
	Running      bool           `json:"running"`
	StartedAt    *time.Time     `json:"startedAt"` // null = none since the start
	Items        []batchItemDTO `json:"items"`
}

func (s *server) getBatch(w http.ResponseWriter, _ *http.Request) {
	out := batchDTO{MaxMovies: download.MaxBatch, DelaySeconds: s.Settings.Current().BulkDelaySeconds, Items: []batchItemDTO{}}
	if b := s.Downloads.CurrentBatch(); b != nil {
		out.Running, out.StartedAt = b.Running, &b.StartedAt
		for _, item := range b.Items {
			out.Items = append(out.Items, batchItemDTO(item))
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *server) startBatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MovieIDs []int `json:"movieIds"`
	}
	if !s.readBody(w, r, &body) {
		return
	}
	if err := s.Downloads.StartBatch(r.Context(), body.MovieIDs, s.Settings.BulkDelay()); err != nil {
		s.downloadError(w, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]bool{"running": true})
}

func (s *server) cancelBatch(w http.ResponseWriter, _ *http.Request) {
	s.Downloads.CancelBatch()
	w.WriteHeader(http.StatusNoContent)
}
