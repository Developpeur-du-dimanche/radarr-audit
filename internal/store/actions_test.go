package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestActionJournal(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	score := 5
	a := Action{MovieID: 1, MovieTitle: "Un", Kind: ActionGrab, State: StateSending, Release: "R", SizeBytes: 9, LastHistoryID: 3,
		Before: &FileSummary{Quality: "CAM", Score: &score, Verdict: "REDOWNLOAD", Problems: []string{"x"}}}
	if err := s.CreateAction(ctx, &a); err != nil || a.ID == 0 {
		t.Fatalf("id = %d, err = %v", a.ID, err)
	}
	double := Action{MovieID: 1, Kind: ActionAutoSearch, State: StateSending}
	if err := s.CreateAction(ctx, &double); err == nil {
		t.Error("two active actions for one movie")
	}
	list, err := s.ActiveActions(ctx)
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], a) {
		t.Fatalf("active = %+v, want %+v (err %v)", list, a, err)
	}

	a.State, a.Message, a.DownloadID, a.Progress, a.After = StateImported, "ok", "H", 1, &FileSummary{Quality: "Bluray"}
	if err := s.UpdateAction(ctx, &a); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ActiveActions(ctx); len(list) != 0 {
		t.Errorf("still active: %+v", list)
	}
	if err := s.CreateAction(ctx, &double); err != nil {
		t.Errorf("new action after the end of the first: %v", err)
	}
	if last, err := s.LastAction(ctx, 1); err != nil || last == nil || last.ID != double.ID {
		t.Errorf("last = %+v (err %v)", last, err)
	}
	if last, err := s.LastAction(ctx, 2); err != nil || last != nil {
		t.Errorf("last action of another movie = %+v (err %v)", last, err)
	}
	list, err = s.RecentActions(ctx, 10)
	if err != nil || len(list) != 2 || list[0].ID != double.ID || !reflect.DeepEqual(list[1], a) {
		t.Errorf("recent = %+v (err %v)", list, err)
	}
}

func TestReplaceMovieKeepsTheRest(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	if err := complete(t, s, sampleSnapshot()); err != nil {
		t.Fatal(err)
	}
	cursor, err := s.HistoryCursor(ctx, "http://a")
	if err != nil {
		t.Fatal(err)
	}
	before := load(t, s)
	movie := before.Movies[0]
	movie.Title = "Un bis"
	file := MovieFile{ID: 99, MovieID: movie.ID, AddedAt: t0, Languages: []string{}, CustomFormats: []string{}}
	event := HistoryEvent{ID: 500, MovieID: movie.ID, EventType: "downloadFolderImported", Date: t0.Add(24 * time.Hour), Languages: []string{}, Data: map[string]string{}}
	if err := s.ReplaceMovie(ctx, movie, &file, []HistoryEvent{event}); err != nil {
		t.Fatal(err)
	}
	after := load(t, s)
	if len(after.Movies) != 2 || len(after.Files) != 2 || len(after.Profiles) != 1 {
		t.Fatalf("library = %+v", after)
	}
	found := false
	for _, f := range after.Files {
		found = found || f.ID == 99
		if f.ID == 10 {
			t.Error("the replaced file is still there")
		}
	}
	if !found {
		t.Error("the new file is missing")
	}
	// Otherwise the next incremental scan would skip the events of other movies.
	if again, err := s.HistoryCursor(ctx, "http://a"); err != nil || !again.Equal(cursor) {
		t.Errorf("history cursor moved from %v to %v (err %v)", cursor, again, err)
	}
}
