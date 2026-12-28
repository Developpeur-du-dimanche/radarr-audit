package download

import (
	"context"
	"errors"
	"slices"
	"time"

	"radarr-audit/internal/store"
)

// MaxBatch limits a grouped search, to avoid being banned by the indexers.
const MaxBatch = 20

var (
	ErrBatchSize    = errors.New("sélectionner entre 1 et 20 films")
	ErrBatchRunning = errors.New("une recherche groupée est déjà en cours")
)

type BatchStatus string

const (
	BatchPending   BatchStatus = "PENDING"
	BatchRunning   BatchStatus = "RUNNING"
	BatchDone      BatchStatus = "DONE"    // search over, see the journal for its result
	BatchRefused   BatchStatus = "REFUSED" // see the message
	BatchCancelled BatchStatus = "CANCELLED"
)

type BatchItem struct {
	MovieID    int
	MovieTitle string
	Status     BatchStatus
	Message    string
}

// Batch is a grouped automatic search. It only lives in memory: after a
// restart, the movies left are not searched without a new request of the user.
type Batch struct {
	StartedAt time.Time
	Running   bool
	Items     []BatchItem

	cancel context.CancelFunc
}

// StartBatch searches the movies one after the other, with a pause in between.
func (s *Service) StartBatch(ctx context.Context, movieIDs []int, pause time.Duration) error {
	ids := slices.Clone(movieIDs)
	slices.Sort(ids)
	if len(slices.Compact(ids)) != len(movieIDs) || len(movieIDs) == 0 || len(movieIDs) > MaxBatch {
		return ErrBatchSize
	}
	analysis, err := s.library.Current(ctx)
	if err != nil {
		return err
	}
	b := &Batch{StartedAt: time.Now().UTC(), Running: true}
	for _, id := range movieIDs {
		report := analysis.Find(id)
		if report == nil {
			return ErrUnknownMovie
		}
		b.Items = append(b.Items, BatchItem{MovieID: id, MovieTitle: report.Movie.Title, Status: BatchPending})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrStopping
	}
	if s.batch != nil && s.batch.Running {
		return ErrBatchRunning
	}
	batchCtx, cancel := context.WithCancel(s.ctx)
	b.cancel = cancel
	s.batch = b
	s.revision++
	s.log.Info("recherche groupée démarrée", "films", len(b.Items), "pause", pause)
	s.wg.Go(func() {
		defer cancel()
		s.runBatch(batchCtx, b, pause)
	})
	return nil
}

// CancelBatch drops the movies not searched yet. The searches already sent to
// Radarr go on.
func (s *Service) CancelBatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batch != nil && s.batch.Running {
		s.batch.cancel()
	}
}

// CurrentBatch returns a copy of the last batch, or nil.
func (s *Service) CurrentBatch() *Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batch == nil {
		return nil
	}
	return &Batch{StartedAt: s.batch.StartedAt, Running: s.batch.Running, Items: slices.Clone(s.batch.Items)}
}

func (s *Service) runBatch(ctx context.Context, b *Batch, pause time.Duration) {
	set := func(i int, status BatchStatus, message string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		b.Items[i].Status, b.Items[i].Message = status, message
		s.revision++
	}
	for i := range b.Items {
		if ctx.Err() != nil {
			set(i, BatchCancelled, "")
			continue
		}
		set(i, BatchRunning, "")
		action, err := s.AutoSearch(ctx, b.Items[i].MovieID)
		if err != nil {
			set(i, BatchRefused, userMessage(err))
		} else {
			s.waitForSearch(ctx, action)
			set(i, BatchDone, "")
		}
		if i < len(b.Items)-1 {
			sleep(ctx, pause)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b.Running = false
	s.revision++
	s.log.Info("recherche groupée terminée", "annulee", ctx.Err() != nil)
}

// waitForSearch returns once Radarr has finished searching, so that two
// searches of a batch never overlap.
func (s *Service) waitForSearch(ctx context.Context, action store.Action) {
	interval := time.Second
	if s.poll > 0 {
		interval = s.poll
	}
	for deadline := time.Now().Add(unconfirmedLimit); time.Now().Before(deadline) && ctx.Err() == nil; {
		last, err := s.store.LastAction(ctx, action.MovieID)
		if err == nil && (last == nil || last.ID != action.ID || (last.State != store.StateSearching && last.State != store.StateSending)) {
			return
		}
		sleep(ctx, interval)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
