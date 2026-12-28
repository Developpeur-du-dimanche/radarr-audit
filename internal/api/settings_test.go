package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/settings"
)

func send(t *testing.T, h http.Handler, method, path string, body any, want int) []byte {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := request(h, method, path, func(r *http.Request) {
		if body != nil {
			*r = *newRequest(method, path, string(raw))
		}
	})
	if w.Code != want {
		t.Fatalf("%s %s = %d, want %d (%s)", method, path, w.Code, want, w.Body)
	}
	return w.Body.Bytes()
}

func TestSettingsPreviewThenSave(t *testing.T) {
	h, fake := scannedWithFake(t)
	requests := len(fake.Requests())
	verdict := func(id string) audit.Verdict { return get[movieDetailDTO](t, h, "/api/movies/"+id).Verdict }

	page := get[settingsDTO](t, h, "/api/settings")
	if len(page.Rules) != len(audit.Rules) || len(page.Tags) == 0 {
		t.Fatalf("settings = %+v", page)
	}
	v := page.Current
	v.Audit.Severities[audit.PlainH264] = audit.Critical
	var preview previewDTO
	if err := json.Unmarshal(send(t, h, "POST", "/api/settings/preview", v, 200), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Changed == 0 || len(preview.Examples) != preview.Changed || slices.Equal(preview.Before, preview.After) {
		t.Errorf("preview = %+v", preview)
	}
	if verdict("9") != audit.OK {
		t.Error("the preview was applied")
	}
	send(t, h, "PUT", "/api/settings", v, 200)
	if verdict("9") != audit.Redownload {
		t.Error("the verdicts were not computed again")
	}
	if got := get[settingsDTO](t, h, "/api/settings").Current.Audit.Severities[audit.PlainH264]; got != audit.Critical {
		t.Errorf("saved severity = %s", got)
	}

	v.BulkDelaySeconds = 0
	send(t, h, "PUT", "/api/settings", v, 422)
	send(t, h, "PUT", "/api/settings", map[string]int{"nope": 1}, 400)
	if len(fake.Requests()) != requests {
		t.Error("changing a setting must not query Radarr")
	}
}

func TestOriginalVersionTag(t *testing.T) {
	h, _ := scannedWithFake(t)
	v := settings.Defaults()
	for _, tag := range get[settingsDTO](t, h, "/api/settings").Tags {
		if tag.Label == "vo" {
			v.Audit.OriginalVersionTags = append(v.Audit.OriginalVersionTags, tag.ID)
		}
	}
	send(t, h, "PUT", "/api/settings", v, 200)
	for _, f := range get[movieDetailDTO](t, h, "/api/movies/2").AllFindings {
		if f.Rule == audit.MissingFrench && f.Status != audit.Passed {
			t.Errorf("finding = %+v", f)
		}
	}
}

func TestExceptions(t *testing.T) {
	h, fake := scannedWithFake(t)
	movie := func() movieDetailDTO { return get[movieDetailDTO](t, h, "/api/movies/2") }
	if movie().Verdict != audit.Redownload {
		t.Fatal("movie 2 should have defects")
	}

	send(t, h, "POST", "/api/movies/2/exceptions?rule=missing_french", nil, 204)
	if m := movie(); m.Verdict != audit.Redownload || m.Accepted || slices.ContainsFunc(m.Findings, func(f findingDTO) bool { return f.Rule == audit.MissingFrench }) {
		t.Errorf("one rule ignored = %+v", m.movieDTO)
	}
	send(t, h, "POST", "/api/movies/2/exceptions", nil, 204)
	if m := movie(); m.Verdict != audit.OK || !m.Accepted || len(m.Findings) != 0 {
		t.Errorf("movie ignored = %+v", m.movieDTO)
	}
	if list := get[movieListDTO](t, h, "/api/movies?accepted=true"); list.Total != 1 || list.Items[0].ID != 2 {
		t.Errorf("filter = %+v", list)
	}
	send(t, h, "DELETE", "/api/movies/2/exceptions", nil, 204)
	send(t, h, "DELETE", "/api/movies/2/exceptions?rule=missing_french", nil, 204)
	if m := movie(); m.Verdict != audit.Redownload {
		t.Errorf("exceptions removed = %+v", m.movieDTO)
	}
	send(t, h, "POST", "/api/movies/2/exceptions?rule=nope", nil, 400)
	send(t, h, "POST", "/api/movies/6/exceptions", nil, 404) // no file

	// The exception belongs to the file, not to the movie.
	send(t, h, "POST", "/api/movies/2/exceptions", nil, 204)
	change := func(id float64) {
		fake.Edit("moviefile", func(items []map[string]any) []map[string]any {
			for i, f := range items {
				if f["movieId"] == 2.0 {
					replaced := map[string]any{}
					for k, value := range f {
						replaced[k] = value
					}
					replaced["id"] = id
					items[i] = replaced
				}
			}
			return items
		})
		before := get[scanStateDTO](t, h, "/api/scan").LastSuccess.ID
		request(h, "POST", "/api/scan", nil)
		waitUntil(t, "scan", func() bool { return get[scanStateDTO](t, h, "/api/scan").LastSuccess.ID > before })
	}
	change(movieFileID(t, fake.Edit))
	if movie().Verdict != audit.OK {
		t.Error("a scan of the same file dropped the exception")
	}
	change(9999)
	if m := movie(); m.Verdict != audit.Redownload || m.Accepted {
		t.Errorf("file replaced = %+v", m.movieDTO)
	}
}

func movieFileID(t *testing.T, edit func(string, func([]map[string]any) []map[string]any)) (id float64) {
	t.Helper()
	edit("moviefile", func(items []map[string]any) []map[string]any {
		for _, f := range items {
			if f["movieId"] == 2.0 {
				id = f["id"].(float64)
			}
		}
		return items
	})
	return id
}

func TestBatchOverHTTP(t *testing.T) {
	h, _ := scannedWithFake(t)
	if b := get[batchDTO](t, h, "/api/batch"); b.MaxMovies != 20 || b.DelaySeconds != 30 || b.StartedAt != nil {
		t.Errorf("initial batch = %+v", b)
	}
	ids := func(ids ...int) map[string][]int { return map[string][]int{"movieIds": ids} }
	send(t, h, "POST", "/api/batch", ids(), 400)
	send(t, h, "POST", "/api/batch", ids(1, 999), 404)
	send(t, h, "POST", "/api/batch", ids(1, 2), 202)
	send(t, h, "POST", "/api/batch", ids(3), 409)
	send(t, h, "DELETE", "/api/batch", nil, 204)
	waitUntil(t, "cancellation", func() bool { return !get[batchDTO](t, h, "/api/batch").Running })
	if b := get[batchDTO](t, h, "/api/batch"); len(b.Items) != 2 || b.Items[1].Status != "CANCELLED" {
		t.Errorf("cancelled batch = %+v", b)
	}
	if strings.Contains(request(h, "GET", "/api/batch", nil).Body.String(), "null") {
		t.Error("the batch has a null field")
	}
}
