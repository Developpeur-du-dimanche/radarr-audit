package download

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/radarrtest"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/store"
)

// Movie 2 has defects that Radarr does not see, movie 1 is fine, movie 6 has no
// file.
const (
	badMovie  = 2
	goodMovie = 1
	noFile    = 6
)

type env struct {
	*Service
	fake   *radarrtest.Server
	client *flaky
	store  *store.Store
	logs   *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// flaky loses the answer to a grab that Radarr did receive.
type flaky struct {
	*radarr.Client
	loseAnswer atomic.Bool
}

func (f *flaky) GrabRelease(ctx context.Context, guid radarr.Secret, indexerID int) error {
	err := f.Client.GrabRelease(ctx, guid, indexerID)
	if f.loseAnswer.Load() {
		return errors.New("timeout")
	}
	return err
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
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{fake: fake, client: &flaky{Client: radarr.New(base, radarrtest.APIKey)}, store: st, logs: &syncBuffer{}}
	log := slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	scanner := scan.New(e.client, st, srv.URL, log)
	t.Cleanup(scanner.Close)
	if _, _, err := scanner.Start(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "scan", func() bool { return scanner.Current() == nil })
	e.Service = newService(e.client, st, scan.NewAnalyzer(st, audit.DefaultSettings()), scanner, log, 5*time.Millisecond)
	t.Cleanup(e.Close)
	return e
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s: not reached", what)
}

// search returns the opaque id of the release whose title has this suffix.
func (e *env) search(t *testing.T, movieID int, suffix string) string {
	t.Helper()
	if err := e.StartSearch(context.Background(), movieID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "search", func() bool { return !e.SearchState(movieID).Running })
	state := e.SearchState(movieID)
	if state.Err != nil {
		t.Fatal(state.Err)
	}
	for _, c := range state.Candidates {
		if strings.HasSuffix(c.Release.Title, suffix) {
			return c.ID
		}
	}
	t.Fatalf("no release %q", suffix)
	return ""
}

func (e *env) last(t *testing.T) store.Action {
	t.Helper()
	list, err := e.store.RecentActions(context.Background(), 1)
	if err != nil || len(list) == 0 {
		t.Fatalf("actions = %v, err = %v", list, err)
	}
	return list[0]
}

func (e *env) waitFor(t *testing.T, state store.ActionState) store.Action {
	t.Helper()
	eventually(t, string(state), func() bool { return e.last(t).State == state })
	return e.last(t)
}

func (e *env) posts() (n int) {
	for _, r := range e.fake.Requests() {
		if strings.HasPrefix(r, http.MethodPost) {
			n++
		}
	}
	return n
}

func TestGrabUntilImport(t *testing.T) {
	e := setup(t)
	id := e.search(t, badMovie, "-GOOD")
	a, err := e.Grab(context.Background(), badMovie, id, false)
	if err != nil || a.State != store.StateWaiting || a.Before == nil {
		t.Fatalf("action = %+v, err = %v", a, err)
	}
	if _, err := e.Grab(context.Background(), badMovie, id, false); !errors.Is(err, ErrBusy) {
		t.Errorf("second grab: %v", err)
	}
	if _, err := e.AutoSearch(context.Background(), badMovie); !errors.Is(err, ErrBusy) {
		t.Errorf("search during a grab: %v", err)
	}
	e.fake.Step()
	if a := e.waitFor(t, store.StateDownloading); a.Progress == 0 || a.DownloadID == "" {
		t.Errorf("downloading = %+v", a)
	}
	e.fake.Step()
	e.fake.Step()
	e.waitFor(t, store.StateImporting)
	e.fake.Step()
	a = e.waitFor(t, store.StateImported)
	if a.After == nil || a.After.Codec != "HEVC" || len(a.Before.Problems) == 0 || len(a.After.Problems) != 0 {
		t.Errorf("before = %+v, after = %+v", a.Before, a.After)
	}
	if e.posts() != 1 {
		t.Errorf("%d POST, want 1", e.posts())
	}
	analysis, err := e.library.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r := analysis.Find(badMovie); r.Audit.Verdict != audit.OK {
		t.Errorf("verdict after import = %s", r.Audit.Verdict)
	}
	if strings.Contains(e.logs.String(), "FAKEPASSKEY") {
		t.Error("a passkey was logged")
	}
}

func TestDoubleClickSendsOneRequest(t *testing.T) {
	e := setup(t)
	id := e.search(t, badMovie, "-GOOD")
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 10 {
		wg.Go(func() {
			if _, err := e.Grab(context.Background(), badMovie, id, false); err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrBusy) && !errors.Is(err, ErrQueued) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 || e.posts() != 1 {
		t.Errorf("accepted = %d, POST = %d", accepted.Load(), e.posts())
	}
}

func TestRefusedBeforeSending(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rejected, foreign := e.search(t, badMovie, "-SMALL"), e.search(t, goodMovie, "-OTHER")
	good := e.search(t, badMovie, "-GOOD") // replaces the first search of the movie

	check := func(name string, want error, movieID int, id string, accept bool) {
		t.Helper()
		if _, err := e.Grab(ctx, movieID, id, accept); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	check("replaced search", ErrExpired, badMovie, rejected, true)
	check("id of another movie", ErrExpired, goodMovie, good, false)
	check("release of another movie", ErrWrongMovie, goodMovie, foreign, true)
	check("rejected without consent", ErrRejected, badMovie, e.search(t, badMovie, "-SMALL"), false)
	if _, err := e.AutoSearch(ctx, 999); !errors.Is(err, ErrUnknownMovie) {
		t.Errorf("unknown movie: %v", err)
	}
	if err := e.StartSearch(ctx, 999); !errors.Is(err, ErrUnknownMovie) {
		t.Errorf("search of an unknown movie: %v", err)
	}
	e.fake.Fail("/api/v3/queue", 400)
	good = e.search(t, badMovie, "-GOOD")
	check("queue unreadable", ErrQueueUnavailable, badMovie, good, false)
	e.fake.Fail("/api/v3/queue", 0)

	e.mu.Lock()
	e.searches[badMovie].startedAt = time.Now().Add(-releaseTTL)
	e.mu.Unlock()
	check("30 minutes later", ErrExpired, badMovie, good, false)
	if e.SearchState(badMovie) != nil {
		t.Error("expired search still shown")
	}
	if e.posts() != 0 {
		t.Errorf("%d POST, want 0", e.posts())
	}
	if list, _ := e.store.RecentActions(ctx, 10); len(list) != 0 {
		t.Errorf("journal = %+v", list)
	}
}

// The movie is being downloaded by someone else than this application.
func TestMovieAlreadyQueued(t *testing.T) {
	e := setup(t)
	if _, err := e.client.SearchMovie(context.Background(), noFile); err != nil {
		t.Fatal(err)
	}
	e.fake.Step()
	e.fake.Step()
	if _, err := e.AutoSearch(context.Background(), noFile); !errors.Is(err, ErrQueued) {
		t.Errorf("err = %v", err)
	}
	if queued, err := e.InQueue(context.Background(), noFile); err != nil || !queued {
		t.Errorf("queued = %v, err = %v", queued, err)
	}
}

func TestRadarrRefuses(t *testing.T) {
	e := setup(t)
	id := e.search(t, badMovie, "-NOINDEXER")
	if _, err := e.Grab(context.Background(), badMovie, id, false); !errors.Is(err, ErrIndexer) {
		t.Errorf("409: %v", err)
	}
	if a := e.last(t); a.State != store.StateFailed || a.Message != ErrIndexer.Error() {
		t.Errorf("409 journal = %+v", a)
	}
	id = e.search(t, badMovie, "-GOOD")
	e.fake.ForgetReleases()
	if _, err := e.Grab(context.Background(), badMovie, id, false); !errors.Is(err, ErrExpired) {
		t.Errorf("404: %v", err)
	}
	if e.SearchState(badMovie) != nil {
		t.Error("forgotten search still shown")
	}
}

func TestLostAnswerIsFollowedNotSentAgain(t *testing.T) {
	e := setup(t)
	id := e.search(t, badMovie, "-GOOD")
	e.client.loseAnswer.Store(true)
	if a, err := e.Grab(context.Background(), badMovie, id, false); err != nil || a.State != store.StateWaiting || a.Message == "" {
		t.Fatalf("action = %+v, err = %v", a, err)
	}
	for range 4 {
		e.fake.Step()
	}
	e.waitFor(t, store.StateImported)
	if e.posts() != 1 {
		t.Errorf("%d POST, want 1", e.posts())
	}
}

func TestWhichErrorsAreDefinite(t *testing.T) {
	for code, want := range map[int]store.ActionState{400: store.StateFailed, 500: store.StateFailed, 502: store.StateWaiting, 504: store.StateWaiting} {
		e := setup(t)
		id := e.search(t, badMovie, "-GOOD")
		e.fake.Fail("/api/v3/release", code)
		a, err := e.Grab(context.Background(), badMovie, id, false)
		if got := e.last(t).State; got != want || (err != nil) != (want == store.StateFailed) {
			t.Errorf("%d: state = %s, action = %+v, err = %v", code, got, a, err)
		}
		if e.posts() != 1 {
			t.Errorf("%d: %d POST, want 1", code, e.posts())
		}
	}
}

func TestDownloadProblems(t *testing.T) {
	t.Run("blocked", func(t *testing.T) {
		e := setup(t)
		if _, err := e.Grab(context.Background(), badMovie, e.search(t, badMovie, "-BLOCKED"), false); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			e.fake.Step()
		}
		if a := e.waitFor(t, store.StateImportBlocked); !strings.Contains(a.Message, "Not an upgrade") {
			t.Errorf("message = %q", a.Message)
		}
	})
	t.Run("failed", func(t *testing.T) {
		e := setup(t)
		if _, err := e.Grab(context.Background(), badMovie, e.search(t, badMovie, "-FAIL"), false); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			e.fake.Step()
		}
		e.waitFor(t, store.StateFailedPending)
		e.fake.Step()
		if a := e.waitFor(t, store.StateFailed); a.Message == "" || strings.Contains(a.Message, "FAKEPASSKEY") || a.After != nil {
			t.Errorf("action = %+v", a)
		}
	})
}

func TestAutoSearch(t *testing.T) {
	e := setup(t)
	if a, err := e.AutoSearch(context.Background(), goodMovie); err != nil || a.State != store.StateSearching {
		t.Fatalf("action = %+v, err = %v", a, err)
	}
	e.fake.Step()
	e.waitFor(t, store.StateNothing)

	if _, err := e.AutoSearch(context.Background(), noFile); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		e.fake.Step()
	}
	if a := e.waitFor(t, store.StateImported); a.Release == "" || a.After == nil || a.Before != nil {
		t.Errorf("action = %+v", a)
	}
}

func TestTrackingResumesAfterRestart(t *testing.T) {
	e := setup(t)
	if _, err := e.Grab(context.Background(), badMovie, e.search(t, badMovie, "-GOOD"), false); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if err := e.StartSearch(context.Background(), goodMovie); !errors.Is(err, ErrStopping) {
		t.Errorf("search while stopping: %v", err)
	}
	for range 4 {
		e.fake.Step()
	}
	again := newService(e.client, e.store, e.library, e.refresher, e.log, 5*time.Millisecond)
	defer again.Close()
	e.waitFor(t, store.StateImported)
}

func TestSearchOrderAndIdleTracker(t *testing.T) {
	e := setup(t)
	e.search(t, badMovie, "-GOOD")
	list := e.SearchState(badMovie).Candidates
	if !list[0].Comparison.Recommended() || list[len(list)-1].Selectable {
		t.Errorf("first = %+v, last = %+v", list[0], list[len(list)-1])
	}
	for _, r := range e.fake.Requests() {
		if strings.Contains(r, "/queue") || strings.HasPrefix(r, http.MethodPost) {
			t.Errorf("unexpected request without any action: %s", r)
		}
	}
}
