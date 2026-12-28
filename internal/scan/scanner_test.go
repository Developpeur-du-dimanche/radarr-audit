package scan

import (
	"context"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"radarr-audit/internal/radarr"
	"radarr-audit/internal/radarrtest"
	"radarr-audit/internal/store"
)

type env struct {
	fake    *radarrtest.Server
	store   *store.Store
	scanner *Scanner
	client  Radarr
	dir     string
}

func setup(t *testing.T) *env {
	t.Helper()
	fake, err := radarrtest.New("../../testdata/radarr")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{fake: fake, client: radarr.New(base, radarrtest.APIKey), dir: t.TempDir()}
	if e.store, err = store.Open(context.Background(), e.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.Close() })
	e.scanner = New(e.client, e.store, srv.URL, slog.New(slog.DiscardHandler))
	t.Cleanup(e.scanner.Close)
	return e
}

func (e *env) scan(t *testing.T, full bool) {
	t.Helper()
	if _, started, err := e.scanner.Start(context.Background(), full); err != nil || !started {
		t.Fatalf("started = %v, err = %v", started, err)
	}
	e.scanner.wg.Wait()
}

func (e *env) library(t *testing.T) store.Library {
	t.Helper()
	lib, err := e.store.LoadLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func (e *env) last(t *testing.T, status store.ScanStatus) *store.Scan {
	t.Helper()
	sc, err := e.store.LastScan(context.Background(), status)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestFullScan(t *testing.T) {
	e := setup(t)
	e.scan(t, false)
	if sc := e.last(t, store.ScanSucceeded); sc == nil || sc.HistoryMode != store.HistoryFull || sc.RadarrVersion == "" {
		t.Fatalf("scan = %+v, failure = %+v", sc, e.last(t, store.ScanFailed))
	}
	lib := e.library(t)
	if len(lib.Profiles) != 1 || len(lib.Movies) != 9 || len(lib.Files) != 8 || len(lib.History) != 21 {
		t.Fatalf("counts = %d %d %d %d", len(lib.Profiles), len(lib.Movies), len(lib.Files), len(lib.History))
	}
	files := map[int]store.MovieFile{}
	for _, f := range lib.Files {
		files[f.MovieID] = f
	}
	if s := files[1].CustomFormatScore; s == nil || *s != 50 {
		t.Errorf("score must come from /moviefile, not from /movie: %v", s)
	}
	if m := files[1].MediaInfo; m.Width != 1920 || m.Height != 800 || m.DurationSeconds != 6723 || len(m.Audio) != 2 {
		t.Errorf("media info = %+v", m)
	}
	if files[5].MediaInfo != nil {
		t.Error("absent media info must stay absent")
	}
	if a := files[7].MediaInfo.Audio; len(a) != 2 || a[0].Codec != "AC3" || a[1].Language != "eng" {
		t.Errorf("flat audio fields not used: %+v", a)
	}
	if items := lib.Profiles[0].Items; items[4].ID != 1001 || len(items[4].Qualities) != 2 || items[5].ID != 7 {
		t.Errorf("profile items = %+v", items)
	}
}

func TestScanIsReadOnly(t *testing.T) {
	e := setup(t)
	e.scan(t, false)
	e.scan(t, false)
	for _, r := range e.fake.Requests() {
		if !strings.HasPrefix(r, "GET /") || strings.Contains(r, "/release") || strings.Contains(r, "/command") {
			t.Errorf("forbidden request: %s", r)
		}
	}
}

func TestPasskeysAreNeverStored(t *testing.T) {
	e := setup(t)
	e.scan(t, false)
	if err := e.store.Close(); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(e.dir, "*"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no database file: %v", err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "FAKEPASSKEY") {
			t.Errorf("%s contains a passkey", filepath.Base(path))
		}
	}
}

func TestSecondScanIsIncremental(t *testing.T) {
	e := setup(t)
	e.scan(t, false)
	e.fake.Edit("history", func(items []map[string]any) []map[string]any {
		return append(items, map[string]any{"id": 500, "movieId": 1, "eventType": "grabbed", "date": "2025-08-01T00:00:00Z"})
	})
	e.scan(t, false)
	if sc := e.last(t, store.ScanSucceeded); sc == nil || sc.HistoryMode != store.HistoryIncremental || sc.HistoryEvents != 22 {
		t.Errorf("scan = %+v", sc)
	}
	// Newest event of the fixtures minus one hour of overlap.
	if all := strings.Join(e.fake.Requests(), "\n"); !strings.Contains(all, "since?date=2025-07-01T08%3A00%3A00Z") {
		t.Errorf("requests:\n%s", all)
	}
	e.scan(t, true)
	if sc := e.last(t, store.ScanSucceeded); sc == nil || sc.HistoryMode != store.HistoryFull || sc.HistoryEvents != 22 {
		t.Errorf("forced full scan = %+v", sc)
	}
}

func TestFailedScanKeepsPreviousResult(t *testing.T) {
	for _, path := range []string{"system/status", "history/since", "qualityprofile", "movie", "moviefile"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			e.scan(t, false)
			before := e.library(t)
			e.fake.Fail("/api/v3/"+path, 404)
			e.scan(t, false)
			if sc := e.last(t, store.ScanFailed); sc == nil || !strings.Contains(sc.Error, "404") {
				t.Errorf("failure = %+v", sc)
			}
			if !reflect.DeepEqual(before, e.library(t)) {
				t.Error("previous result altered")
			}
			if e.scanner.Current() != nil {
				t.Error("a new scan must be possible")
			}
		})
	}
}

func TestLargeLibraryIsPagedAndBatched(t *testing.T) {
	e := setup(t)
	const movies, events = 250, 2500
	generate := func(n int, item func(i int) map[string]any) func([]map[string]any) []map[string]any {
		return func([]map[string]any) []map[string]any {
			out := make([]map[string]any, n)
			for i := range out {
				out[i] = item(i + 1)
			}
			return out
		}
	}
	e.fake.Edit("movie", generate(movies, func(i int) map[string]any {
		return map[string]any{"id": i, "title": fmt.Sprint(i), "hasFile": true, "movieFileId": i}
	}))
	e.fake.Edit("moviefile", generate(movies, func(i int) map[string]any { return map[string]any{"id": i, "movieId": i} }))
	e.fake.Edit("history", generate(events, func(i int) map[string]any {
		return map[string]any{"id": i, "movieId": i%movies + 1, "date": "2025-01-01T00:00:00Z"}
	}))
	e.scan(t, false)
	if sc := e.last(t, store.ScanSucceeded); sc == nil || sc.MovieFiles != movies || sc.HistoryEvents != events {
		t.Fatalf("scan = %+v, failure = %+v", sc, e.last(t, store.ScanFailed))
	}
	count := map[string]int{}
	for _, r := range e.fake.Requests() {
		path, _, _ := strings.Cut(r, "?")
		count[path]++
	}
	if count["GET /api/v3/moviefile"] != 3 || count["GET /api/v3/history"] != 3 {
		t.Errorf("requests = %v", count)
	}
}

// blockingClient holds the scan at its first step until cancelled.
type blockingClient struct{ Radarr }

func (blockingClient) Status(ctx context.Context) (radarr.SystemStatus, error) {
	<-ctx.Done()
	return radarr.SystemStatus{}, ctx.Err()
}

func TestOneScanAtATimeAndCleanStop(t *testing.T) {
	e := setup(t)
	s := New(blockingClient{e.client}, e.store, "x", slog.New(slog.DiscardHandler))
	first, started, err := s.Start(context.Background(), false)
	if err != nil || !started {
		t.Fatal(started, err)
	}
	second, started, err := s.Start(context.Background(), false)
	if err != nil || started || second.ScanID != first.ScanID {
		t.Errorf("second = %+v, started = %v, err = %v", second, started, err)
	}
	s.Close()
	if sc := e.last(t, store.ScanFailed); sc == nil || !strings.Contains(sc.Error, "interrompu") {
		t.Errorf("scan = %+v", sc)
	}
	if _, _, err := s.Start(context.Background(), false); err == nil {
		t.Error("no scan may start after Close")
	}
}

// shiftedClient reports more events than it returns, as when a movie is deleted
// while the pages are being read.
type shiftedClient struct{ Radarr }

func (c shiftedClient) HistoryPage(ctx context.Context, page int) ([]radarr.HistoryRecord, int, error) {
	records, total, err := c.Radarr.HistoryPage(ctx, page)
	return records, total + 1, err
}

func TestIncompleteHistoryIsReadAgain(t *testing.T) {
	e := setup(t)
	e.scanner.client = shiftedClient{e.client}
	e.scan(t, false)
	e.scanner.client = e.client
	for _, want := range []store.HistoryMode{store.HistoryFull, store.HistoryIncremental} {
		e.scan(t, false)
		if sc := e.last(t, store.ScanSucceeded); sc == nil || sc.HistoryMode != want {
			t.Errorf("mode = %s, want %s", sc.HistoryMode, want)
		}
	}
}

func TestNextDelay(t *testing.T) {
	e, ctx := setup(t), context.Background()
	now := time.Now()
	if d := e.scanner.nextDelay(ctx, time.Hour, now); d != 0 {
		t.Errorf("first scan delay = %s", d)
	}
	e.fake.Fail("/api/v3/movie", 404)
	e.scan(t, false) // a failure counts as an attempt
	started := e.last(t, store.ScanFailed).StartedAt
	for elapsed, want := range map[time.Duration]time.Duration{
		20 * time.Minute: 40 * time.Minute, 3 * time.Hour: 0, -5 * time.Hour: time.Hour,
	} {
		if d := e.scanner.nextDelay(ctx, time.Hour, started.Add(elapsed)); d != want {
			t.Errorf("after %s: %s, want %s", elapsed, d, want)
		}
	}
}

func TestParsing(t *testing.T) {
	for raw, want := range map[string]int{"1:52:03": 6723, "52:03": 3123, "0:00": 0, "": 0, "abc": 0, "1:xx": 0, "-1:10": 0} {
		if got := parseRunTime(raw); got != want {
			t.Errorf("parseRunTime(%q) = %d, want %d", raw, got, want)
		}
	}
	for raw, want := range map[string][2]int{"1920x800": {1920, 800}, "0x0": {}, "": {}, "1920": {}, "ax b": {}} {
		if w, h := parseResolution(raw); w != want[0] || h != want[1] {
			t.Errorf("parseResolution(%q) = %d, %d", raw, w, h)
		}
	}
}
