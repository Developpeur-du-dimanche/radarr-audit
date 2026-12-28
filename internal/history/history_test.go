package history

import (
	"testing"
	"time"
)

var (
	sd    = Quality{ID: 2, Name: "DVD", Revision: 1}
	hd    = Quality{ID: 7, Name: "Bluray-1080p", Resolution: 1080, Revision: 1}
	ranks = map[int]int{2: 0, 7: 5, 3: 4, 15: 4}
)

// ev builds an event; the position in the list gives its date.
func ev(kind, download string, edits ...func(*Event)) Event {
	e := Event{Type: kind, DownloadID: download, Release: "rel-" + download, Quality: hd}
	for _, edit := range edits {
		edit(&e)
	}
	return e
}

func quality(q Quality) func(*Event) { return func(e *Event) { e.Quality = q } }
func score(n int) func(*Event)       { return func(e *Event) { e.Score = &n } }
func file(id string) func(*Event)    { return func(e *Event) { e.FileID = id } }
func reason(r string) func(*Event)   { return func(e *Event) { e.Reason = r } }
func release(r string) func(*Event)  { return func(e *Event) { e.Release = r } }
func message(m string) func(*Event)  { return func(e *Event) { e.Message = m } }
func dated(events []Event) []Event {
	for i := range events {
		events[i].ID = i + 1
		events[i].Date = time.Date(2025, 1, 1, i, 0, 0, 0, time.UTC)
	}
	return events
}

func TestStatus(t *testing.T) {
	tests := map[string]struct {
		events          []Event
		noFile          bool
		want            Status
		redownloads     int
		replacedUnknown bool
	}{
		"no history":             {want: Unknown},
		"no history and no file": {noFile: true, want: Never},
		"one import":             {events: []Event{ev(Grabbed, "A"), ev(Imported, "A")}, want: Never},
		"two imports":            {events: []Event{ev(Imported, "A"), ev(Imported, "B")}, want: Redownloaded, redownloads: 1},
		"three imports":          {events: []Event{ev(Imported, "A"), ev(Imported, "B"), ev(Imported, "C")}, want: Redownloaded, redownloads: 2},
		"grab without import":    {events: []Event{ev(Imported, "A"), ev(Grabbed, "B")}, want: Never},
		"same download, two files": {events: []Event{ev(Imported, "A", file("1")), ev(Imported, "a", file("2"))},
			want: Never},
		"same file, no download id": {events: []Event{ev(Imported, "", file("1")), ev(Imported, "", file("1"))}, want: Never},
		"no identifier at all":      {events: []Event{ev(Imported, ""), ev(Imported, "")}, want: Redownloaded, redownloads: 1},
		"back to a former release": {events: []Event{ev(Imported, "A"), ev(Imported, "B"), ev(Imported, "A")},
			want: Redownloaded, redownloads: 2},
		"re-encoded and renamed, never imported again": {events: []Event{ev(Imported, "A"), ev("movieFileRenamed", "")}, want: Never},
		"folder import is not a download":              {events: []Event{ev("movieFolderImported", "")}, want: Unknown},
		"manual file upgraded": {events: []Event{ev(FileDeleted, "", reason(ReasonUpgrade)), ev(Imported, "A")},
			want: Never, replacedUnknown: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := Rebuild(dated(tt.events), !tt.noFile, ranks)
			if got.Status != tt.want || len(got.Redownloads) != tt.redownloads || got.ReplacedUnknown != tt.replacedUnknown {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestOutcome(t *testing.T) {
	proper := hd
	proper.Revision = 2
	tests := map[string]struct {
		old, current Event
		want         Outcome
		basis        Basis
	}{
		"better quality": {ev(Imported, "A", quality(sd)), ev(Imported, "B"), Improved, ByQuality},
		"worse quality despite the score": {ev(Imported, "A", score(0)), ev(Imported, "B", quality(sd), score(100)),
			Degraded, ByQuality},
		"proper":       {ev(Imported, "A"), ev(Imported, "B", quality(proper)), Improved, ByRevision},
		"better score": {ev(Imported, "A", score(0)), ev(Imported, "B", score(50)), Improved, ByScore},
		"worse score":  {ev(Imported, "A", score(0)), ev(Imported, "B", score(-5)), Degraded, ByScore},
		"same group": {ev(Imported, "A", quality(Quality{ID: 3})), ev(Imported, "B", quality(Quality{ID: 15})),
			Equivalent, ByNothing},
		"missing score":   {ev(Imported, "A"), ev(Imported, "B", score(50)), Equivalent, ByNothing},
		"unknown quality": {ev(Imported, "A", quality(Quality{})), ev(Imported, "B"), OutcomeUnknown, ByNothing},
		"not in the profile, by resolution": {ev(Imported, "A", quality(Quality{ID: 90, Resolution: 720})), ev(Imported, "B"),
			Improved, ByQuality},
		"not in the profile, no resolution": {ev(Imported, "A", quality(Quality{ID: 90})), ev(Imported, "B"),
			OutcomeUnknown, ByNothing},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := Rebuild(dated([]Event{tt.old, tt.current}), true, ranks).Redownloads[0]
			if got.Outcome != tt.want || got.Basis != tt.basis {
				t.Errorf("got %s by %q, want %s by %q", got.Outcome, got.Basis, tt.want, tt.basis)
			}
		})
	}
}

func TestDeletionReason(t *testing.T) {
	for _, why := range []string{ReasonUpgrade, "Manual", "MissingFromDisk", ""} {
		events := []Event{ev(FileDeleted, "", reason("ManualOverride")), ev(Imported, "A"), ev(Grabbed, "B")}
		if why != "" {
			events = append(events, ev(FileDeleted, "", reason(why)))
		}
		got := Rebuild(dated(append(events, ev(Imported, "B"))), true, ranks)
		if got.Status != Redownloaded || got.Redownloads[0].DeletionReason != why {
			t.Errorf("reason %q: %+v", why, got)
		}
	}
}

func TestAttempts(t *testing.T) {
	tests := map[string]struct {
		events []Event
		want   []AttemptStatus
	}{
		"imported":  {[]Event{ev(Grabbed, "A"), ev(Imported, "a")}, nil},
		"failed":    {[]Event{ev(Grabbed, "A"), ev(DownloadFailed, "A", message("boom"))}, []AttemptStatus{AttemptFailed}},
		"ignored":   {[]Event{ev(Grabbed, "A"), ev(DownloadIgnored, "A")}, []AttemptStatus{AttemptIgnored}},
		"no ending": {[]Event{ev(Grabbed, "A"), ev(Imported, "B")}, []AttemptStatus{AttemptNoImport}},
		"failed, then grabbed again and imported": {
			[]Event{ev(Grabbed, "A"), ev(DownloadFailed, "A"), ev(Grabbed, "A"), ev(Imported, "A")}, []AttemptStatus{AttemptFailed}},
		"failure after the import": {[]Event{ev(Grabbed, "A"), ev(Imported, "A"), ev(DownloadFailed, "A")}, nil},
		"matched by release name": {
			[]Event{ev(Grabbed, "", release("X")), ev(Imported, "Z", release("x"))}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := Rebuild(dated(tt.events), true, ranks).Attempts
			if len(got) != len(tt.want) {
				t.Fatalf("attempts = %+v", got)
			}
			for i := range got {
				if got[i].Status != tt.want[i] {
					t.Errorf("attempt %d = %+v", i, got[i])
				}
			}
			if name == "failed" && got[0].Message != "boom" {
				t.Error("message lost")
			}
		})
	}
}
