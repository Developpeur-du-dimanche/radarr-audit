package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"radarr-audit/internal/radarrtest"
	"radarr-audit/internal/store"
)

func post(h http.Handler, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, newRequest("POST", path, body))
	return w
}

func newRequest(method, path, body string) *http.Request {
	return httptest.NewRequest(method, path, strings.NewReader(body))
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what + ": not reached")
}

func scannedWithFake(t *testing.T) (http.Handler, *radarrtest.Server) {
	t.Helper()
	h, fake := newHandlerWithFake(t, "", "")
	request(h, "POST", "/api/scan", nil)
	waitUntil(t, "scan", func() bool { return get[scanStateDTO](t, h, "/api/scan").LastSuccess != nil })
	return h, fake
}

func TestDownloadOverHTTP(t *testing.T) {
	h, _ := scannedWithFake(t)
	const path = "/api/movies/2/download"
	if d := get[movieDownloadDTO](t, h, path); d.Search != nil || d.Action != nil || d.InQueue == nil || *d.InQueue {
		t.Errorf("initial state = %+v", d)
	}
	if w := post(h, "/api/movies/2/search", ""); w.Code != http.StatusAccepted {
		t.Fatalf("search = %d %s", w.Code, w.Body)
	}
	waitUntil(t, "search", func() bool { d := get[movieDownloadDTO](t, h, path); return d.Search != nil && !d.Search.Running })

	body := request(h, "GET", path, nil).Body.String()
	for _, secret := range []string{"FAKEPASSKEY", "tracker.invalid", "guid", "magnet"} {
		if strings.Contains(body, secret) {
			t.Errorf("the browser received %q", secret)
		}
	}
	releases := get[movieDownloadDTO](t, h, path).Search.Releases
	find := func(suffix string) releaseDTO {
		i := slices.IndexFunc(releases, func(r releaseDTO) bool { return strings.HasSuffix(r.Title, suffix) })
		if i < 0 {
			t.Fatalf("no release %q", suffix)
		}
		return releases[i]
	}
	good, rejected := find("-GOOD"), find("-SMALL")
	if !good.Recommended || len(good.Fixes) == 0 || good.SizeChange == nil {
		t.Errorf("good release = %+v", good)
	}
	if !rejected.Rejected || !rejected.Selectable || len(rejected.Rejections) != 2 {
		t.Errorf("rejected release = %+v", rejected)
	}

	grab := func(id, extra string) string { return `{"releaseId":"` + id + `"` + extra + `}` }
	for name, tt := range map[string]struct {
		path, body string
		want       int
	}{
		"not JSON":            {"/api/movies/2/grab", "", 400},
		"no release":          {"/api/movies/2/grab", "{}", 400},
		"unknown field":       {"/api/movies/2/grab", grab(good.ID, `,"guid":"x"`), 400},
		"too large":           {"/api/movies/2/grab", grab(strings.Repeat("a", maxBodySize), ""), 400},
		"unknown release":     {"/api/movies/2/grab", grab("nope", ""), 410},
		"consent needed":      {"/api/movies/2/grab", grab(rejected.ID, ""), 422},
		"other movie":         {"/api/movies/2/grab", grab(find("-OTHER").ID, `,"acceptRejected":true`), 422},
		"unknown movie":       {"/api/movies/999/auto-search", "", 404},
		"bad id":              {"/api/movies/x/search", "", 400},
		"accepted (last one)": {"/api/movies/1/auto-search", "", 202},
	} {
		if w := post(h, tt.path, tt.body); w.Code != tt.want {
			t.Errorf("%s = %d, want %d (%s)", name, w.Code, tt.want, w.Body)
		}
	}

	if w := post(h, "/api/movies/2/grab", grab(good.ID, "")); w.Code != http.StatusAccepted {
		t.Fatalf("grab = %d %s", w.Code, w.Body)
	}
	if w := post(h, "/api/movies/2/grab", grab(good.ID, "")); w.Code != http.StatusConflict {
		t.Errorf("second grab = %d", w.Code)
	}
	if d := get[movieDownloadDTO](t, h, path); d.Action == nil || d.Action.Release != good.Title {
		t.Errorf("active action = %+v", d.Action)
	}
	if list := get[[]actionDTO](t, h, "/api/actions"); len(list) != 2 || list[0].MovieID != 2 || !list[0].Active || list[0].Before == nil {
		t.Errorf("journal = %+v", list)
	}
	if a := get[scanStateDTO](t, h, "/api/scan").Activity; a.Movies[2] != store.StateWaiting || a.Revision == 0 {
		t.Errorf("activity = %+v", a)
	}
}

func TestDownloadsAreProtected(t *testing.T) {
	h, fake := newHandlerWithFake(t, "me", "pw")
	for _, path := range []string{"/api/movies/2/search", "/api/movies/2/grab", "/api/movies/2/auto-search"} {
		if w := request(h, "POST", path, nil); w.Code != 401 {
			t.Errorf("%s without credentials = %d", path, w.Code)
		}
		w := request(h, "POST", path, func(r *http.Request) {
			r.SetBasicAuth("me", "pw")
			r.Header.Set("Origin", "https://evil.invalid")
		})
		if w.Code != 403 {
			t.Errorf("%s from another site = %d", path, w.Code)
		}
	}
	if n := len(fake.Requests()); n != 0 {
		t.Errorf("%d requests reached Radarr", n)
	}
}
