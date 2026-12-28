package radarr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, subPath string, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL + subPath)
	if err != nil {
		t.Fatal(err)
	}
	c := New(base, "secret-key")
	c.backoff = time.Millisecond
	return c
}

func TestRequestShape(t *testing.T) {
	c := newTestClient(t, "/radarr", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/radarr/api/v3/moviefile" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query()["movieId"]; len(got) != 2 {
			t.Errorf("movieId = %v", got)
		}
		if r.Header.Get("X-Api-Key") != "secret-key" || strings.Contains(r.URL.String(), "secret-key") {
			t.Error("the API key must be sent in the header only")
		}
		_, _ = fmt.Fprint(w, `[{"id":5,"movieId":1,"customFormatScore":-10}]`)
	})
	files, err := c.MovieFiles(context.Background(), []int{1, 2})
	if err != nil || len(files) != 1 || files[0].CustomFormatScore == nil || *files[0].CustomFormatScore != -10 {
		t.Fatalf("files = %+v, err = %v", files, err)
	}
}

func TestGetRetries(t *testing.T) {
	tests := map[string]struct {
		codes     []int // status of each successive attempt
		wantCalls int32
		wantErr   int
	}{
		"recovers after 5xx": {[]int{503, 500, 200}, 3, 0},
		"gives up":           {[]int{500, 500, 500, 200}, 3, 500},
		"no retry on 401":    {[]int{401, 200}, 1, 401},
		"no retry on 404":    {[]int{404, 200}, 1, 404},
		"redirect refused":   {[]int{302, 200}, 1, 302},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			c := newTestClient(t, "", func(w http.ResponseWriter, _ *http.Request) {
				code := tt.codes[calls.Add(1)-1]
				if code == 302 {
					w.Header().Set("Location", "/login")
				}
				w.WriteHeader(code)
				_, _ = fmt.Fprint(w, `{"version":"6"}`)
			})
			_, err := c.Status(context.Background())
			var status *StatusError
			if errors.As(err, &status) != (tt.wantErr != 0) || (status != nil && status.Code != tt.wantErr) {
				t.Errorf("err = %v", err)
			}
			if calls.Load() != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls.Load(), tt.wantCalls)
			}
		})
	}
}

func TestTruncatedBodyIsRetried(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, "", func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "100")
		}
		_, _ = fmt.Fprint(w, `{"version":"6"}`)
	})
	if s, err := c.Status(context.Background()); err != nil || s.Version != "6" || calls.Load() != 2 {
		t.Fatalf("status = %+v, err = %v, calls = %d", s, err, calls.Load())
	}
}

func TestHTMLResponseIsAnError(t *testing.T) {
	c := newTestClient(t, "", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>") })
	if _, err := c.Movies(context.Background()); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	var current, peak atomic.Int32
	c := newTestClient(t, "", func(w http.ResponseWriter, _ *http.Request) {
		n := current.Add(1)
		defer current.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		time.Sleep(10 * time.Millisecond)
		_, _ = fmt.Fprint(w, `{}`)
	})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := c.Status(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if peak.Load() > maxConcurrent {
		t.Errorf("peak = %d", peak.Load())
	}
}

func TestHistoryDataDropsSecrets(t *testing.T) {
	raw := `{"DownloadUrl":"https://t/dl?passkey=PK","guid":"https://t/PK","NzbInfoUrl":"https://t/PK",
		"FileId":"12","Reason":"Upgrade","Size":null,"message":"échec sur https://t/dl?passkey=PK puis magnet:?xt=PK"}`
	var d HistoryData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	if d["fileid"] != "12" || d["reason"] != "Upgrade" || len(d) != 3 {
		t.Errorf("data = %v", d)
	}
	if strings.Contains(fmt.Sprint(d), "PK") {
		t.Errorf("secret kept: %v", d)
	}
}

func TestPostIsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	answer := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	c := newTestClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		answer(w, r)
	})
	var status *StatusError
	if err := c.GrabRelease(context.Background(), "guid", 1); !errors.As(err, &status) || errors.Is(err, ErrNotSent) {
		t.Errorf("err = %v", err)
	}
	// The connection breaks after the request: Radarr may have acted on it.
	answer = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	if err := c.GrabRelease(context.Background(), "guid", 1); err == nil || errors.Is(err, ErrNotSent) {
		t.Errorf("lost answer: err = %v", err)
	}
	if _, err := c.SearchMovie(context.Background(), 1); err == nil {
		t.Error("lost answer: no error")
	}
	if _, err := c.SearchReleases(context.Background(), 1); err == nil {
		t.Error("search: no error")
	}
	if calls.Load() != 4 {
		t.Errorf("%d requests, want 4", calls.Load())
	}
}

func TestUnreachableRadarrMeansNotSent(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if err := New(base, "k").GrabRelease(context.Background(), "guid", 1); !errors.Is(err, ErrNotSent) {
		t.Errorf("err = %v", err)
	}
}

func TestReleaseSecretsAreMasked(t *testing.T) {
	c := newTestClient(t, "", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[{"guid":"https://t.invalid/1?passkey=PASS","downloadUrl":"https://t.invalid/2?passkey=PASS",
			"magnetUrl":"magnet:?tr=PASS","title":"A","rejections":["see https://t.invalid/3?passkey=PASS now",null]}]`)
	})
	got, err := c.SearchReleases(context.Background(), 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("releases = %v, err = %v", got, err)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{string(encoded), fmt.Sprintf("%v %+v %#v %s", got, got, got, got[0].GUID)} {
		if strings.Contains(text, "PASS") {
			t.Errorf("secret printed: %s", text)
		}
	}
	if !strings.Contains(got[0].GUID.Reveal(), "PASS") || got[0].Rejections[0] != "see [URL masquée] now" {
		t.Errorf("release = %+v", got[0])
	}
}
