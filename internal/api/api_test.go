package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
	"time"

	"radarr-audit/internal/download"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/radarrtest"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/settings"
	"radarr-audit/internal/store"
)

var testFrontend = fstest.MapFS{
	"index.html":      {Data: []byte("<title>app</title>")},
	"assets/app-1.js": {Data: []byte("js")},
}

func newHandler(t *testing.T, user, password string) http.Handler {
	t.Helper()
	h, _ := newHandlerWithFake(t, user, password)
	return h
}

func newHandlerWithFake(t *testing.T, user, password string) (http.Handler, *radarrtest.Server) {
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
	log := slog.New(slog.DiscardHandler)
	client := radarr.New(base, radarrtest.APIKey)
	scanner := scan.New(client, st, srv.URL, log)
	t.Cleanup(scanner.Close)
	prefs, err := settings.Open(context.Background(), st, log)
	if err != nil {
		t.Fatal(err)
	}
	analyzer := scan.NewAnalyzer(st, prefs.Current().Audit)
	downloads := download.New(client, st, analyzer, scanner, log)
	t.Cleanup(downloads.Close)
	return New(Options{Store: st, Scanner: scanner, Log: log, Web: testFrontend,
		Analyzer: analyzer, Downloads: downloads, Settings: prefs, RadarrPublicURL: base, AuthUser: user, AuthPassword: password}), fake
}

func request(h http.Handler, method, path string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAccessControl(t *testing.T) {
	login := func(user, password string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(user, password) }
	}
	tests := map[string]struct {
		method, path string
		edit         func(*http.Request)
		want         int
	}{
		"health is public": {"GET", "/healthz", nil, 200},
		"no credentials":   {"GET", "/api/scan", nil, 401},
		"wrong password":   {"GET", "/api/scan", login("me", "no"), 401},
		"wrong user":       {"GET", "/api/scan", login("you", "pw"), 401},
		"authenticated":    {"GET", "/api/scan", login("me", "pw"), 200},
		"POST needs auth":  {"POST", "/api/scan", nil, 401},
		"cross-site POST": {"POST", "/api/scan", func(r *http.Request) {
			r.SetBasicAuth("me", "pw")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}, 403},
		"foreign origin POST": {"POST", "/api/scan", func(r *http.Request) {
			r.SetBasicAuth("me", "pw")
			r.Header.Set("Origin", "https://evil.invalid")
		}, 403},
		"same-origin POST": {"POST", "/api/scan", func(r *http.Request) {
			r.SetBasicAuth("me", "pw")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
		}, 202},
	}
	h := newHandler(t, "me", "pw")
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if w := request(h, tt.method, tt.path, tt.edit); w.Code != tt.want {
				t.Errorf("code = %d, want %d (%s)", w.Code, tt.want, w.Body)
			}
		})
	}
}

func TestScanLifecycle(t *testing.T) {
	h := newHandler(t, "", "")
	state := func() (out scanStateDTO) {
		w := request(h, "GET", "/api/scan", nil)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if s := state(); s.Current != nil || s.LastSuccess != nil || s.LastFailure != nil {
		t.Fatalf("initial state = %+v", s)
	}
	if w := request(h, "POST", "/api/scan", nil); w.Code != http.StatusAccepted {
		t.Fatalf("code = %d", w.Code)
	}
	deadline := time.Now().Add(20 * time.Second)
	s := state()
	for ; s.Current != nil && time.Now().Before(deadline); s = state() {
		time.Sleep(10 * time.Millisecond)
	}
	if s = state(); s.LastSuccess == nil || s.LastSuccess.Movies != 9 || s.LastFailure != nil {
		t.Fatalf("final state = %+v", s)
	}
}
