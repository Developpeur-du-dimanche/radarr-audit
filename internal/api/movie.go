package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"radarr-audit/internal/history"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/store"
)

type movieDetailDTO struct {
	movieDTO
	OriginalTitle    string           `json:"originalTitle"`
	OriginalLanguage string           `json:"originalLanguage"`
	RuntimeMinutes   int              `json:"runtimeMinutes"`
	Monitored        bool             `json:"monitored"`
	Tags             []string         `json:"tags"`
	Genres           []string         `json:"genres"`
	RootFolder       string           `json:"rootFolder"`
	RadarrURL        string           `json:"radarrUrl"`
	AllFindings      []findingDTO     `json:"allFindings"` // every enabled rule
	FileDetails      *fileDetailsDTO  `json:"fileDetails"`
	RedownloadList   []redownloadDTO  `json:"redownloadList"` // newest first
	Attempts         []attemptDTO     `json:"attempts"`       // newest first
	ReplacedUnknown  bool             `json:"replacedUnknownFile"`
	Timeline         []timelineRowDTO `json:"timeline"` // newest first
}

type fileDetailsDTO struct {
	RelativePath  string           `json:"relativePath"`
	SceneName     string           `json:"sceneName"`
	ReleaseGroup  string           `json:"releaseGroup"`
	Edition       string           `json:"edition"`
	Languages     []string         `json:"languages"`
	CustomFormats []string         `json:"customFormats"`
	MediaInfo     *store.MediaInfo `json:"mediaInfo"` // null = never analysed
}

type importDTO struct {
	Date      time.Time `json:"date"`
	Release   string    `json:"release"`
	Quality   string    `json:"quality"`
	SizeBytes *int64    `json:"sizeBytes"`
	// Frozen at the time of the import: not comparable with the current score.
	ScoreAtImport *int `json:"scoreAtImport"`
}

type redownloadDTO struct {
	Old            importDTO       `json:"old"`
	New            importDTO       `json:"new"`
	Outcome        history.Outcome `json:"outcome"`
	Basis          history.Basis   `json:"basis"`
	DeletionReason string          `json:"deletionReason"`
	Upgrade        bool            `json:"upgrade"` // Radarr itself recorded an upgrade
}

type attemptDTO struct {
	Date      time.Time             `json:"date"`
	Release   string                `json:"release"`
	Quality   string                `json:"quality"`
	SizeBytes *int64                `json:"sizeBytes"`
	Indexer   string                `json:"indexer"`
	Status    history.AttemptStatus `json:"status"`
	Message   string                `json:"message,omitempty"`
}

type timelineRowDTO struct {
	ID          int       `json:"id"`
	Date        time.Time `json:"date"`
	Type        string    `json:"type"`
	SourceTitle string    `json:"sourceTitle"`
	Quality     string    `json:"quality"`
	Reason      string    `json:"reason,omitempty"`
	Message     string    `json:"message,omitempty"`
}

func toImportDTO(i history.Import) importDTO {
	return importDTO{Date: i.Date, Release: i.Release, Quality: i.Quality.Name, SizeBytes: i.SizeBytes, ScoreAtImport: i.Score}
}

func newestFirst[A, B any](in []A, f func(A) B) []B {
	out := make([]B, 0, len(in))
	for _, v := range slices.Backward(in) {
		out = append(out, f(v))
	}
	return out
}

func (s *server) getMovie(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "identifiant de film invalide")
		return
	}
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	i := slices.IndexFunc(a.Reports, func(rep scan.Report) bool { return rep.Movie.ID == id })
	if i < 0 {
		s.writeError(w, http.StatusNotFound, "film introuvable dans le dernier scan")
		return
	}
	rep := a.Reports[i]

	out := movieDetailDTO{
		movieDTO: toMovieDTO(rep), OriginalTitle: rep.Movie.OriginalTitle, OriginalLanguage: rep.Movie.OriginalLanguage,
		RuntimeMinutes: rep.Movie.RuntimeMinutes, RadarrURL: s.RadarrPublicURL.JoinPath("movie", url.PathEscape(rep.Movie.TitleSlug)).String(),
		Monitored: rep.Movie.Monitored, Tags: append([]string{}, rep.Tags...), Genres: append([]string{}, rep.Movie.Genres...),
		RootFolder: rep.Movie.RootFolder, AllFindings: []findingDTO{}, ReplacedUnknown: rep.History.ReplacedUnknown,
		RedownloadList: newestFirst(rep.History.Redownloads, func(d history.Redownload) redownloadDTO {
			return redownloadDTO{Old: toImportDTO(d.Old), New: toImportDTO(d.New), Outcome: d.Outcome, Basis: d.Basis,
				DeletionReason: d.DeletionReason, Upgrade: d.DeletionReason == history.ReasonUpgrade}
		}),
		Attempts: newestFirst(rep.History.Attempts, func(t history.Attempt) attemptDTO {
			return attemptDTO{Date: t.Date, Release: t.Release, Quality: t.Quality.Name, SizeBytes: t.SizeBytes,
				Indexer: t.Indexer, Status: t.Status, Message: t.Message}
		}),
		Timeline: newestFirst(rep.Events, func(e store.HistoryEvent) timelineRowDTO {
			return timelineRowDTO{ID: e.ID, Date: e.Date, Type: e.EventType, SourceTitle: e.SourceTitle,
				Quality: e.Quality.Name, Reason: e.Data["reason"], Message: e.Data["message"]}
		}),
	}
	for _, f := range rep.Audit.Findings {
		out.AllFindings = append(out.AllFindings, toFindingDTO(f))
	}
	if f := rep.File; f != nil {
		out.FileDetails = &fileDetailsDTO{RelativePath: f.RelativePath, SceneName: f.SceneName, ReleaseGroup: f.ReleaseGroup,
			Edition: f.Edition, Languages: f.Languages, CustomFormats: f.CustomFormats, MediaInfo: f.MediaInfo}
	}
	s.writeJSON(w, http.StatusOK, out)
}
