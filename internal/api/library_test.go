package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// scanned returns a handler whose first scan is complete.
func scanned(t *testing.T) http.Handler {
	t.Helper()
	h := newHandler(t, "", "")
	request(h, "POST", "/api/scan", nil)
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if get[scanStateDTO](t, h, "/api/scan").LastSuccess != nil {
			return h
		}
	}
	t.Fatal("scan did not finish")
	return nil
}

func get[T any](t *testing.T, h http.Handler, path string) (out T) {
	t.Helper()
	w := request(h, "GET", path, nil)
	if w.Code != 200 {
		t.Fatalf("GET %s = %d %s", path, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBeforeFirstScan(t *testing.T) {
	h := newHandler(t, "", "")
	if s := get[summaryDTO](t, h, "/api/summary"); s.LastScan != nil || s.Movies != 0 || len(s.Verdicts) != 5 {
		t.Errorf("summary = %+v", s)
	}
	if body := request(h, "GET", "/api/movies", nil).Body.String(); !strings.Contains(body, `"items":[]`) {
		t.Errorf("body = %s", body)
	}
}

func TestVerdictsOnFixtures(t *testing.T) {
	h := scanned(t)
	want := map[int]string{
		1: "OK",         // upgraded, H.265, VFF
		2: "REDOWNLOAD", // no French track, score below the minimum
		3: "REDOWNLOAD", // XviD DVD, forbidden by the profile
		4: "REDOWNLOAD", // CAM, truncated
		5: "CANDIDATE",  // never analysed, but 720p is under the profile cutoff
		6: "MISSING",
		7: "OK",        // flat audio fields of an older Radarr
		8: "CANDIDATE", // VFQ only
		9: "OK",
	}
	list := get[movieListDTO](t, h, "/api/movies")
	if list.Total != 9 {
		t.Fatalf("total = %d", list.Total)
	}
	for _, m := range list.Items {
		if string(m.Verdict) != want[m.ID] {
			t.Errorf("%d %s = %s, want %s: %+v", m.ID, m.Title, m.Verdict, want[m.ID], m.Findings)
		}
	}
	// Each dashboard figure must match the list it links to.
	summary := get[summaryDTO](t, h, "/api/summary")
	check := func(param string, counts []countDTO) {
		for _, c := range counts {
			path := "/api/movies?" + param + "=" + url.QueryEscape(c.Value)
			if got := get[movieListDTO](t, h, path).Total; got != c.Count {
				t.Errorf("%s: %d movies, summary says %d", path, got, c.Count)
			}
		}
	}
	check("verdict", summary.Verdicts)
	check("history", summary.History)
	if len(summary.Facets) != len(facets) {
		t.Errorf("facets = %v", summary.Facets)
	}
	for name, counts := range summary.Facets {
		if len(counts) == 0 {
			t.Errorf("%s: no value on the fixtures", name)
		}
		check(name, counts)
	}
	for _, r := range summary.Rules {
		check("rule", []countDTO{{string(r.Rule), r.Count}})
	}
}

func TestListMovies(t *testing.T) {
	h := scanned(t)
	tests := map[string][]int{
		"q=OUBLIE":                                    {1}, // ignores case and accents
		"history=REDOWNLOADED":                        {9, 1},
		"history=REDOWNLOADED&q=phare":                {1},
		"verdict=MISSING&verdict=CANDIDATE&sort=year": {5, 8, 6},
		"rule=vfq_only":                               {8},
		"codec=XviD":                                  {3},
		"codec=inconnu":                               {5},
		"quality=CAM&verdict=OK":                      {},
		"sort=size&order=desc&pageSize=2":             {9, 1},
		"sort=size&order=desc&pageSize=2&page=2":      {7, 8},
		"resolution=SD":                               {3},
		"audio=fra&audio=inconnu&verdict=REDOWNLOAD":  {3, 4},
		"audio=eng":                                   {1, 2, 7},
		"language=French":                             {9, 3},
		"hdr=SDR&codec=HEVC":                          {8, 1},
		"group=GRPA":                                  {2, 7},
		"outcome=IMPROVED":                            {9, 1},
		"monitored=false":                             {},
		"tag=vo":                                      {9, 2},
		"tag=patrimoine&tag=vo&genre=Drama":           {9},
		"rootFolder=/classiques":                      {9},
		"not.verdict=OK&not.verdict=REDOWNLOAD":       {8, 6, 5},
		"not.tag=vo&language=French":                  {3},
		"not.tag=&sort=year":                          {9, 2},    // has at least one tag
		"not.codec=H.264&not.codec=HEVC":              {3, 6, 5}, // a movie without a file is kept
		"not.audio=eng&audio=fra":                     {8, 9, 3},
		"not.rule=cf_below_cutoff":                    {6},
		"tag=vo&not.tag=vo":                           {},
		"sizeMin=8&sizeMax=9":                         {1},
		"sizeMin=1.4&sizeMax=1.4":                     {3},
		"yearMax=1996":                                {9, 3},
		"yearMin=2024":                                {6, 4},
		"scoreMax=-1":                                 {2},
		"scoreMin=1":                                  {8, 1},
		"sizeMin=9&sizeMax=1":                         {},
		"page=50":                                     {},
	}
	for query, want := range tests {
		ids := []int{}
		for _, m := range get[movieListDTO](t, h, "/api/movies?"+query).Items {
			ids = append(ids, m.ID)
		}
		if !slices.Equal(ids, want) {
			t.Errorf("%s = %v, want %v", query, ids, want)
		}
	}
	for _, query := range []string{"verdict=BAD", "history=x", "rule=x", "sort=x", "order=x", "page=0", "pageSize=9999", "sizeMin=x", "not.verdict=BAD", "yearMax=NaN", "page=a"} {
		if w := request(h, "GET", "/api/movies?"+query, nil); w.Code != 400 {
			t.Errorf("%s = %d", query, w.Code)
		}
	}
}

func TestMovieDetail(t *testing.T) {
	h := scanned(t)
	upgraded := get[movieDetailDTO](t, h, "/api/movies/1")
	if len(upgraded.RedownloadList) != 1 {
		t.Fatalf("redownloads = %+v", upgraded.RedownloadList)
	}
	if d := upgraded.RedownloadList[0]; d.Outcome != "IMPROVED" || !d.Upgrade || d.Old.Quality != "Bluray-720p" ||
		d.New.ScoreAtImport == nil || *d.New.ScoreAtImport != 50 {
		t.Errorf("redownload = %+v", d)
	}
	if !strings.HasSuffix(upgraded.RadarrURL, "/movie/900001") || len(upgraded.AllFindings) != 14 || len(upgraded.Timeline) != 5 {
		t.Errorf("detail = %+v", upgraded)
	}

	if m := get[movieDetailDTO](t, h, "/api/movies/3"); m.History != "NEVER" || len(m.Attempts) != 1 || m.Attempts[0].Status != "FAILED" {
		t.Errorf("a failed grab is an attempt, not a redownload: %+v", m)
	}
	if m := get[movieDetailDTO](t, h, "/api/movies/5"); m.History != "UNKNOWN" || m.FileDetails.MediaInfo != nil {
		t.Errorf("file without history = %+v", m)
	}
	if m := get[movieDetailDTO](t, h, "/api/movies/8"); m.History != "NEVER" {
		t.Errorf("a Tdarr re-encode is not a redownload: %+v", m)
	}
	if m := get[movieDetailDTO](t, h, "/api/movies/9"); m.History != "REDOWNLOADED" || m.RedownloadList[0].Upgrade {
		t.Errorf("a manual deletion is not an upgrade: %+v", m)
	}
	if m := get[movieDetailDTO](t, h, "/api/movies/6"); m.File != nil || m.FileDetails != nil || m.Verdict != "MISSING" {
		t.Errorf("movie without a file = %+v", m)
	}
	for path, code := range map[string]int{"/api/movies/999": 404, "/api/movies/abc": 400} {
		if w := request(h, "GET", path, nil); w.Code != code {
			t.Errorf("%s = %d", path, w.Code)
		}
	}
}

func TestNoSecretReachesTheBrowser(t *testing.T) {
	h := scanned(t)
	paths := []string{"/api/scan", "/api/summary", "/api/rules", "/api/movies"}
	for _, id := range "123456789" {
		paths = append(paths, "/api/movies/"+string(id))
	}
	for _, path := range paths {
		body := request(h, "GET", path, nil).Body.String()
		for _, secret := range []string{"FAKEPASSKEY", "fake-api-key", "tracker.invalid"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s contains %s", path, secret)
			}
		}
	}
}
