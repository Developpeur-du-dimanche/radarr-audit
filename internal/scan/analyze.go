package scan

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"sync"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/history"
	"radarr-audit/internal/store"
)

const frenchLanguage = "French" // Radarr language name

// Report is the full analysis of one movie.
type Report struct {
	Movie       store.Movie
	File        *store.MovieFile // nil = no file
	ProfileName string
	Profile     *store.QualityProfile // nil = not found
	Tags        []string              // labels
	Audit       audit.Result
	History     history.Result
	Events      []store.HistoryEvent // oldest first
	Accepted    audit.Accepted       // by the user, for this file
}

// Analyze audits a stored library. It is pure, so changing a setting only
// requires calling it again.
func Analyze(lib store.Library, settings audit.Settings) []Report {
	profiles := make(map[int]store.QualityProfile, len(lib.Profiles))
	for _, p := range lib.Profiles {
		profiles[p.ID] = p
	}
	files := make(map[int]*store.MovieFile, len(lib.Files))
	for i := range lib.Files {
		files[lib.Files[i].MovieID] = &lib.Files[i]
	}
	events := make(map[int][]store.HistoryEvent)
	for _, e := range lib.History {
		events[e.MovieID] = append(events[e.MovieID], e)
	}

	accepted := make(map[int]audit.Accepted)
	for _, e := range lib.Exceptions {
		if f := files[e.MovieID]; f == nil || f.ID != e.MovieFileID {
			continue // expired: the file has changed
		}
		a := accepted[e.MovieID]
		if e.Rule == "" {
			a.All = true
		} else {
			a.Rules = append(a.Rules, audit.RuleID(e.Rule))
		}
		accepted[e.MovieID] = a
	}

	tags := make(map[int]string, len(lib.Tags))
	for _, t := range lib.Tags {
		tags[t.ID] = t.Label
	}

	reports := make([]Report, len(lib.Movies))
	for i, m := range lib.Movies {
		r := Report{Movie: m, File: files[m.ID], Events: events[m.ID], Accepted: accepted[m.ID]}
		for _, id := range m.Tags {
			r.Tags = append(r.Tags, cmp.Or(tags[id], "n° "+strconv.Itoa(id)))
		}
		var profile *audit.Profile
		var ranks map[int]int
		if p, ok := profiles[m.QualityProfileID]; ok {
			r.ProfileName, r.Profile = p.Name, &p
			profile, ranks = toAuditProfile(p), qualityRanks(p)
		}
		var file *audit.File
		if r.File != nil {
			file = toAuditFile(*r.File)
			file.Accepted = r.Accepted
		}
		r.Audit = audit.Evaluate(toAuditMovie(m), file, profile, settings)
		r.History = history.Rebuild(mapSlice(r.Events, toHistoryEvent), r.File != nil, ranks)
		reports[i] = r
	}
	return reports
}

func toAuditMovie(m store.Movie) audit.Movie {
	return audit.Movie{Title: m.Title, OriginalTitle: m.OriginalTitle, Year: m.Year,
		FrenchOriginal: m.OriginalLanguage == frenchLanguage, RuntimeMinutes: m.RuntimeMinutes, Tags: m.Tags}
}

func toAuditFile(f store.MovieFile) *audit.File {
	out := &audit.File{
		SizeBytes: f.SizeBytes, CustomFormatScore: f.CustomFormatScore, CutoffNotMet: f.QualityCutoffNotMet,
		Quality: toAuditQuality(f.Quality),
	}
	for _, name := range []string{f.SceneName, f.RelativePath} {
		if name != "" {
			out.Names = append(out.Names, name)
		}
	}
	if m := f.MediaInfo; m != nil {
		out.Media = &audit.Media{VideoCodec: m.VideoCodec, VideoBitrate: m.VideoBitrate, Width: m.Width, Height: m.Height,
			DurationSeconds: m.DurationSeconds, Audio: mapSlice(m.Audio, func(a store.AudioTrack) audit.AudioTrack {
				return audit.AudioTrack{Language: a.Language, Title: a.Title, Bitrate: a.Bitrate}
			})}
	}
	return out
}

func toAuditQuality(q store.Quality) audit.Quality {
	return audit.Quality{ID: q.ID, Name: q.Name, Source: q.Source, Resolution: q.Resolution, Modifier: q.Modifier}
}

func toAuditProfile(p store.QualityProfile) *audit.Profile {
	out := &audit.Profile{Name: p.Name, AllowedQualities: map[int]bool{}, CutoffName: cutoffName(p),
		MinFormatScore: p.MinFormatScore, CutoffFormatScore: p.CutoffFormatScore}
	for _, item := range p.Items {
		for _, q := range item.Qualities {
			out.AllowedQualities[q.ID] = item.Allowed
		}
	}
	return out
}

// cutoffIndex follows Radarr: without upgrades, the cutoff is the first allowed
// quality. It returns -1 if the cutoff is not in the profile.
func cutoffIndex(p store.QualityProfile) int {
	return slices.IndexFunc(p.Items, func(item store.ProfileItem) bool {
		if !p.UpgradeAllowed {
			return item.Allowed
		}
		return item.ID == p.Cutoff ||
			slices.ContainsFunc(item.Qualities, func(q store.Quality) bool { return q.ID == p.Cutoff })
	})
}

func cutoffName(p store.QualityProfile) string {
	i := cutoffIndex(p)
	if i < 0 {
		return "la qualité cible du profil"
	}
	return p.Items[i].Name
}

// qualityRanks gives the same rank to every quality of a group.
func qualityRanks(p store.QualityProfile) map[int]int {
	ranks := map[int]int{}
	for rank, item := range p.Items {
		for _, q := range item.Qualities {
			ranks[q.ID] = rank
		}
	}
	return ranks
}

func toHistoryEvent(e store.HistoryEvent) history.Event {
	out := history.Event{
		ID: e.ID, Type: e.EventType, Date: e.Date, Release: e.SourceTitle, DownloadID: e.DownloadID,
		FileID: e.Data["fileid"], Reason: e.Data["reason"], Message: e.Data["message"], Indexer: e.Data["indexer"],
		Quality: history.Quality{ID: e.Quality.ID, Name: e.Quality.Name, Resolution: e.Quality.Resolution,
			// "Real" outranks the version, as in Radarr.
			Revision: e.Quality.Real*100 + e.Quality.Version},
	}
	if size, err := strconv.ParseInt(e.Data["size"], 10, 64); err == nil && size > 0 {
		out.SizeBytes = &size
	}
	if score, err := strconv.Atoi(e.Data["customformatscore"]); err == nil {
		out.Score = &score
	}
	return out
}

// Analysis is the audit of the last successful scan. It must not be modified.
type Analysis struct {
	Scan    *store.Scan // nil = no successful scan yet
	Reports []Report
}

// Analyzer serves the current analysis, computed again after each scan.
type Analyzer struct {
	store    *store.Store
	settings audit.Settings

	mu     sync.Mutex
	cached *Analysis // nil = must be computed
}

func NewAnalyzer(st *store.Store, settings audit.Settings) *Analyzer {
	return &Analyzer{store: st, settings: settings}
}

// Settings returns the settings in use.
func (a *Analyzer) Settings() audit.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// SetSettings changes the rules. Verdicts are computed again from the database.
func (a *Analyzer) SetSettings(settings audit.Settings) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.settings, a.cached = settings, nil
}

// Preview audits the library with other settings, without applying them.
func (a *Analyzer) Preview(ctx context.Context, settings audit.Settings) ([]Report, error) {
	lib, err := a.store.LoadLibrary(ctx)
	if err != nil {
		return nil, err
	}
	return Analyze(lib, settings), nil
}

// Invalidate forgets the analysis after a change outside a scan.
func (a *Analyzer) Invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cached = nil
}

// Current returns the analysis of the last successful scan.
func (a *Analyzer) Current(ctx context.Context) (*Analysis, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Read before the library: if a scan ends in between, the id is outdated and
	// the next call computes everything again.
	last, err := a.store.LastScan(ctx, store.ScanSucceeded)
	if err != nil {
		return nil, err
	}
	if last == nil {
		return &Analysis{}, nil
	}
	if a.cached != nil && a.cached.Scan.ID == last.ID {
		return a.cached, nil
	}
	lib, err := a.store.LoadLibrary(ctx)
	if err != nil {
		return nil, err
	}
	a.cached = &Analysis{Scan: last, Reports: Analyze(lib, a.settings)}
	return a.cached, nil
}
