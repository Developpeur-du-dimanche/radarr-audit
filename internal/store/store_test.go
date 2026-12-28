package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sampleSnapshot() Snapshot {
	score := -5
	return Snapshot{
		Source: "http://a", RadarrVersion: "6", HistoryMode: HistoryFull, HistoryComplete: true,
		Profiles: []QualityProfile{{ID: 1, Name: "HD", Cutoff: 7, Items: []ProfileItem{
			{ID: 7, Name: "Bluray-1080p", Allowed: true, Qualities: []Quality{{ID: 7, Name: "Bluray-1080p"}}}}}},
		Tags: []Tag{{ID: 3, Label: "vo"}},
		Movies: []Movie{
			{ID: 1, Title: "Un", Tags: []int{3}, Genres: []string{"Drama"}, RootFolder: "/movies", QualityProfileID: 1, AddedAt: t0},
			{ID: 2, Title: "Deux", Tags: []int{}, Genres: []string{}, QualityProfileID: 1, AddedAt: t0},
		},
		Files: []MovieFile{
			{ID: 10, MovieID: 1, SizeBytes: 5 << 30, AddedAt: t0, Languages: []string{"French"}, CustomFormats: []string{},
				CustomFormatScore: &score, MediaInfo: &MediaInfo{Width: 1920, Height: 800, Audio: []AudioTrack{{Language: "fre"}}}},
			{ID: 11, MovieID: 2, AddedAt: t0, Languages: []string{}, CustomFormats: []string{}},
		},
		History: []HistoryEvent{
			{ID: 100, MovieID: 1, EventType: "grabbed", Date: t0, Languages: []string{}, Data: map[string]string{"size": "1"}},
		},
	}
}

func complete(t *testing.T, s *Store, snap Snapshot) error {
	t.Helper()
	id, err := s.BeginScan(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	return s.CompleteScan(context.Background(), id, t0.Add(time.Minute), snap)
}

func load(t *testing.T, s *Store) Library {
	t.Helper()
	lib, err := s.LoadLibrary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestSnapshotRoundTrip(t *testing.T) {
	s, snap := openTest(t), sampleSnapshot()
	if err := complete(t, s, snap); err != nil {
		t.Fatal(err)
	}
	want := Library{Profiles: snap.Profiles, Tags: snap.Tags, Movies: snap.Movies, Files: snap.Files, History: snap.History}
	if got := load(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	scan, err := s.LastScan(context.Background(), ScanSucceeded)
	if err != nil || scan == nil || scan.Movies != 2 || scan.HistoryEvents != 1 || scan.FinishedAt == nil {
		t.Errorf("scan = %+v, err = %v", scan, err)
	}
}

func TestFailedSaveKeepsPreviousResult(t *testing.T) {
	s := openTest(t)
	if err := complete(t, s, sampleSnapshot()); err != nil {
		t.Fatal(err)
	}
	before := load(t, s)
	bad := sampleSnapshot()
	bad.Movies = bad.Movies[:1]
	bad.Files[1].MovieID = 999 // foreign key violation, late in the transaction
	if err := complete(t, s, bad); err == nil {
		t.Fatal("expected an error")
	}
	if after := load(t, s); !reflect.DeepEqual(before, after) {
		t.Error("the previous scan was altered")
	}
}

func TestIncrementalHistoryUpsertsAndPrunes(t *testing.T) {
	s := openTest(t)
	if err := complete(t, s, sampleSnapshot()); err != nil {
		t.Fatal(err)
	}
	next := sampleSnapshot()
	next.HistoryMode = HistoryIncremental
	next.History = []HistoryEvent{
		{ID: 100, MovieID: 1, EventType: "grabbed", SourceTitle: "updated", Date: t0},
		{ID: 101, MovieID: 2, EventType: "grabbed", Date: t0.Add(time.Hour)},
	}
	if err := complete(t, s, next); err != nil {
		t.Fatal(err)
	}
	if h := load(t, s).History; len(h) != 2 || h[0].SourceTitle != "updated" {
		t.Fatalf("history = %+v", h)
	}
	// Movie 2 leaves Radarr: its history goes too.
	next.Movies, next.Files, next.History = next.Movies[:1], next.Files[:1], nil
	if err := complete(t, s, next); err != nil {
		t.Fatal(err)
	}
	if h := load(t, s).History; len(h) != 1 || h[0].MovieID != 1 {
		t.Fatalf("history = %+v", h)
	}
}

func TestHistoryCursor(t *testing.T) {
	tests := map[string]struct {
		change func(*Snapshot)
		source string
		want   time.Time
	}{
		"newest event":       {func(*Snapshot) {}, "http://a", t0},
		"other instance":     {func(*Snapshot) {}, "http://b", time.Time{}},
		"incomplete history": {func(s *Snapshot) { s.HistoryComplete = false }, "http://a", time.Time{}},
		"empty history":      {func(s *Snapshot) { s.History = nil }, "http://a", time.Time{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s, snap := openTest(t), sampleSnapshot()
			if got, err := s.HistoryCursor(context.Background(), tt.source); err != nil || !got.IsZero() {
				t.Fatalf("cursor before any scan = %v, %v", got, err)
			}
			tt.change(&snap)
			if err := complete(t, s, snap); err != nil {
				t.Fatal(err)
			}
			if got, err := s.HistoryCursor(context.Background(), tt.source); err != nil || !got.Equal(tt.want) {
				t.Errorf("cursor = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestReopenKeepsDataAndClosesInterruptedScan(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := complete(t, s, sampleSnapshot()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginScan(ctx, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(ctx, dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.FailInterruptedScans(ctx, t0); err != nil {
		t.Fatal(err)
	}
	failed, err := s.LastScan(ctx, ScanFailed)
	if err != nil || failed == nil || failed.Error == "" {
		t.Errorf("failed scan = %+v, %v", failed, err)
	}
	if len(load(t, s).Movies) != 2 {
		t.Error("data lost after reopening")
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if s, err := Open(ctx, dir); err == nil {
		_ = s.Close()
		t.Fatal("a newer database must be refused")
	}
}

// A database from an earlier version must keep its scan.
func TestMigrationKeepsExistingMovies(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, dbFile))
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrations.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, string(script)+`;
		INSERT INTO movies VALUES (1, 'Un', '', 'un', 'French', 2000, 90, 1, 1, '1', 1, '[]', '2025-01-01T00:00:00.000Z');
		PRAGMA user_version = 1`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if movies := load(t, s).Movies; len(movies) != 1 || movies[0].Title != "Un" || movies[0].Genres == nil {
		t.Errorf("movies = %+v", movies)
	}
}
