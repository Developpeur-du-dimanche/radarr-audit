package scan

import (
	"context"
	"testing"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/store"
)

func TestAnalyzerFollowsScans(t *testing.T) {
	e, ctx := setup(t), context.Background()
	a := NewAnalyzer(e.store, audit.DefaultSettings())
	if got, err := a.Current(ctx); err != nil || got.Scan != nil || len(got.Reports) != 0 {
		t.Fatalf("before any scan = %+v, %v", got, err)
	}
	e.scan(t, false)
	first, err := a.Current(ctx)
	if err != nil || len(first.Reports) != 9 {
		t.Fatal(err)
	}
	if again, _ := a.Current(ctx); again != first {
		t.Error("the analysis must be cached")
	}
	e.scan(t, false)
	if after, _ := a.Current(ctx); after == first {
		t.Error("a new scan must refresh the analysis")
	}
}

func TestSettingsChangeVerdictWithoutScan(t *testing.T) {
	e := setup(t)
	e.scan(t, false)
	lib := e.library(t)
	settings := audit.DefaultSettings()
	settings.Severities[audit.VFQOnly] = audit.Info
	for _, r := range Analyze(lib, settings) {
		if r.Movie.ID == 8 && r.Audit.Verdict != audit.OK {
			t.Errorf("verdict = %s", r.Audit.Verdict)
		}
	}
}

func TestCutoffName(t *testing.T) {
	p := store.QualityProfile{UpgradeAllowed: true, Cutoff: 1001, Items: []store.ProfileItem{
		{ID: 1, Name: "SDTV"}, {ID: 6, Name: "720p", Allowed: true}, {ID: 1001, Name: "WEB 1080p", Allowed: true}}}
	if got := cutoffName(p); got != "WEB 1080p" {
		t.Errorf("cutoff = %s", got)
	}
	p.UpgradeAllowed = false
	if got := cutoffName(p); got != "720p" {
		t.Errorf("without upgrades = %s", got)
	}
}

func BenchmarkAnalyze5000(b *testing.B) {
	lib := store.Library{}
	for i := range 5000 {
		lib.Movies = append(lib.Movies, store.Movie{ID: i, Title: "Titre", Year: 2011, RuntimeMinutes: 100})
		lib.Files = append(lib.Files, store.MovieFile{ID: i, MovieID: i, SceneName: "Titre.2011.MULTi.VFF.1080p.BluRay.x265-GRP",
			MediaInfo: &store.MediaInfo{VideoCodec: "x265", Width: 1920, Height: 800, DurationSeconds: 6000,
				Audio: []store.AudioTrack{{Language: "fre"}}}})
		for j := range 4 {
			lib.History = append(lib.History, store.HistoryEvent{ID: i*4 + j, MovieID: i, EventType: "downloadFolderImported",
				Date: time.Unix(int64(j), 0)})
		}
	}
	for b.Loop() {
		Analyze(lib, audit.DefaultSettings())
	}
}
