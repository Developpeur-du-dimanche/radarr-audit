package download

import (
	"context"
	"errors"
	"testing"
	"time"

	"radarr-audit/internal/store"
)

func TestBatchSearchesOneByOne(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if err := e.StartBatch(ctx, []int{goodMovie, noFile}, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := e.StartBatch(ctx, []int{3}, 0); !errors.Is(err, ErrBatchRunning) {
		t.Errorf("second batch: %v", err)
	}
	eventually(t, "first search", func() bool { return e.posts() == 1 })
	time.Sleep(50 * time.Millisecond) // the first search is not over
	if e.posts() != 1 {
		t.Error("two searches overlap")
	}
	e.fake.Step()
	eventually(t, "second search", func() bool { return e.posts() == 2 })
	e.fake.Step()
	eventually(t, "end", func() bool { return !e.CurrentBatch().Running })
	for _, item := range e.CurrentBatch().Items {
		if item.Status != BatchDone || item.MovieTitle == "" {
			t.Errorf("item = %+v", item)
		}
	}
}

func TestBatchCanBeCancelled(t *testing.T) {
	e := setup(t)
	if err := e.StartBatch(context.Background(), []int{goodMovie, 3, 4}, time.Hour); err != nil {
		t.Fatal(err)
	}
	eventually(t, "first search", func() bool { return e.posts() == 1 })
	e.fake.Step()
	eventually(t, "pause", func() bool { return e.CurrentBatch().Items[0].Status == BatchDone })
	e.CancelBatch()
	eventually(t, "end", func() bool { return !e.CurrentBatch().Running })
	if items := e.CurrentBatch().Items; items[1].Status != BatchCancelled || items[2].Status != BatchCancelled || e.posts() != 1 {
		t.Errorf("items = %+v, %d POST", items, e.posts())
	}
	if a := e.last(t); a.State != store.StateNothing {
		t.Errorf("the search already sent = %s", a.State)
	}
}

func TestBatchLimitsAndRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tooMany := make([]int, MaxBatch+1)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	for name, ids := range map[string][]int{"empty": nil, "too many": tooMany, "twice the same": {1, 1}} {
		if err := e.StartBatch(ctx, ids, 0); !errors.Is(err, ErrBatchSize) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := e.StartBatch(ctx, []int{1, 999}, 0); !errors.Is(err, ErrUnknownMovie) {
		t.Errorf("unknown movie: %v", err)
	}
	if e.posts() != 0 {
		t.Errorf("%d POST, want 0", e.posts())
	}

	// A refused movie does not stop the others.
	if _, err := e.AutoSearch(ctx, goodMovie); err != nil {
		t.Fatal(err)
	}
	if err := e.StartBatch(ctx, []int{goodMovie, noFile}, 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "second movie", func() bool { return e.posts() == 2 })
	if item := e.CurrentBatch().Items[0]; item.Status != BatchRefused || item.Message == "" {
		t.Errorf("busy movie = %+v", item)
	}
	e.Close() // stops the batch too
	if e.CurrentBatch().Running {
		t.Error("still running after Close")
	}
}
