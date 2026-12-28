package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFrontend(t *testing.T) {
	h := newHandler(t, "", "")
	tests := map[string]struct {
		code         int
		body, header string
	}{
		"/":                    {200, "<title>app", "no-cache"},
		"/bibliotheque?q=a":    {200, "<title>app", "no-cache"},
		"/films/12":            {200, "<title>app", "no-cache"},
		"/index.html":          {200, "<title>app", "no-cache"},
		"/assets/app-1.js":     {200, "js", "immutable"},
		"/assets/old.js":       {404, "", ""},
		"/api/unknown":         {404, "route inconnue", "no-store"},
		"/assets/../../go.mod": {404, "", ""},
	}
	for path, want := range tests {
		w := request(h, "GET", path, nil)
		if w.Code == http.StatusTemporaryRedirect || w.Code == http.StatusMovedPermanently { // cleaned by the mux
			w = request(h, "GET", w.Header().Get("Location"), nil)
		}
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.body) ||
			!strings.Contains(w.Header().Get("Cache-Control"), want.header) {
			t.Errorf("%s = %d %q %v", path, w.Code, w.Body, w.Header())
		}
	}
	if w := request(h, "POST", "/", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d", w.Code)
	}
	if w := request(newHandler(t, "me", "pw"), "GET", "/", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("the frontend must require authentication, got %d", w.Code)
	}
}

func TestScanEvents(t *testing.T) {
	srv := httptest.NewServer(newHandler(t, "", ""))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/scan/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	lines := bufio.NewScanner(resp.Body)
	started := false
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "data:") && !started {
			if !strings.Contains(line, `"lastSuccess":null`) {
				t.Fatalf("first event = %s", line)
			}
			started = true
			post, err := http.Post(srv.URL+"/api/scan", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			_ = post.Body.Close()
		}
		if strings.Contains(line, `"movies":9`) {
			return
		}
	}
	t.Fatalf("the end of the scan was not announced: %v", lines.Err())
}
