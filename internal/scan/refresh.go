package scan

import (
	"context"
	"errors"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

// ErrScanRunning means that a scan is about to replace the whole library.
var ErrScanRunning = errors.New("un scan est en cours")

// RefreshMovie reads one movie again, after an import. It is read-only, like a
// scan. During a scan it does nothing and returns ErrScanRunning: the scan could
// overwrite the update with data read earlier.
func (s *Scanner) RefreshMovie(ctx context.Context, id int) error {
	if s.Current() != nil {
		return ErrScanRunning
	}
	movie, err := s.client.Movie(ctx, id)
	if err != nil {
		return err
	}
	files, err := s.collectFiles(ctx, []radarr.Movie{movie}, func(int, int) {})
	if err != nil {
		return err
	}
	events, err := s.client.MovieHistory(ctx, id)
	if err != nil {
		return err
	}
	if s.Current() != nil {
		return ErrScanRunning
	}
	var file *store.MovieFile
	if len(files) > 0 {
		file = &files[0]
	}
	return s.store.ReplaceMovie(ctx, mapMovie(movie), file, mapSlice(events, mapHistory))
}

// Find returns the report of one movie, or nil.
func (a *Analysis) Find(id int) *Report {
	for i := range a.Reports {
		if a.Reports[i].Movie.ID == id {
			return &a.Reports[i]
		}
	}
	return nil
}

// Summary describes the current file, or returns nil without one.
func (r Report) Summary() *store.FileSummary {
	if r.File == nil {
		return nil
	}
	out := &store.FileSummary{Quality: r.File.Quality.Name, SizeBytes: r.File.SizeBytes, Score: r.File.CustomFormatScore,
		Verdict: string(r.Audit.Verdict), Problems: []string{}}
	if m := r.File.MediaInfo; m != nil {
		out.Codec, out.Width, out.Height = audit.CodecName(m.VideoCodec), m.Width, m.Height
	}
	for _, f := range r.Audit.Findings {
		if f.Problem() && f.Severity != audit.Info {
			out.Problems = append(out.Problems, audit.LabelOf(f.Rule))
		}
	}
	return out
}

// CompareRelease tells what a search result would change for this movie.
func (r Report) CompareRelease(rel radarr.Release, settings audit.Settings) audit.Comparison {
	info := audit.ReleaseInfo{Title: rel.Title, SizeBytes: rel.Size, Score: rel.CustomFormatScore,
		Languages: mapLanguages(rel.Languages), Quality: toAuditQuality(mapQuality(rel.Quality.Quality))}
	var file *audit.File
	if r.File != nil {
		file = toAuditFile(*r.File)
		file.Accepted = r.Accepted
	}
	var profile *audit.Profile
	if r.Profile != nil {
		profile = toAuditProfile(*r.Profile)
		ranks := qualityRanks(*r.Profile)
		rank, known := ranks[info.Quality.ID]
		info.CutoffNotMet = known && rank < cutoffIndex(*r.Profile)
	}
	return audit.Compare(toAuditMovie(r.Movie), file, info, profile, settings)
}
