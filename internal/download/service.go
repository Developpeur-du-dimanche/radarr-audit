// Package download searches releases and asks Radarr to download them, always
// on an explicit request of the user. It never touches files.
package download

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/store"
)

// Radarr is the subset of the client used here.
type Radarr interface {
	SearchReleases(ctx context.Context, movieID int) ([]radarr.Release, error)
	GrabRelease(ctx context.Context, guid radarr.Secret, indexerID int) error
	SearchMovie(ctx context.Context, movieID int) (radarr.Command, error)
	Command(ctx context.Context, id int) (radarr.Command, error)
	MovieHistory(ctx context.Context, movieID int) ([]radarr.HistoryRecord, error)
	Queue(ctx context.Context) ([]radarr.QueueItem, error)
}

// Library gives access to the audited movies.
type Library interface {
	Current(ctx context.Context) (*scan.Analysis, error)
	Settings() audit.Settings
	Invalidate()
}

// Refresher reads one movie again after an import.
type Refresher interface {
	RefreshMovie(ctx context.Context, id int) error
}

// Errors the user can understand and act on.
var (
	ErrUnknownMovie     = errors.New("film introuvable dans le dernier scan")
	ErrBusy             = errors.New("une action est déjà en cours pour ce film")
	ErrQueued           = errors.New("ce film est déjà dans la file de téléchargement de Radarr")
	ErrExpired          = errors.New("cette recherche a expiré, relancer la recherche")
	ErrWrongMovie       = errors.New("Radarr n'associe pas cette release à ce film")
	ErrRejected         = errors.New("Radarr rejette cette release : une confirmation explicite est nécessaire")
	ErrIndexer          = errors.New("l'indexeur n'a pas pu fournir la release")
	ErrTooManySearches  = errors.New("trop de recherches en cours, réessayer dans un instant")
	ErrQueueUnavailable = errors.New("impossible de vérifier la file de Radarr, rien n'a été envoyé")
	ErrStopping         = errors.New("application en cours d'arrêt")
)

const (
	fastPoll = 5 * time.Second
	slowPoll = 15 * time.Second
	fastFor  = 2 * time.Minute // after the last change
	queueTTL = 5 * time.Second
)

type Service struct {
	client    Radarr
	store     *store.Store
	library   Library
	refresher Refresher
	log       *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}
	poll   time.Duration // overridden by tests

	mu       sync.Mutex
	closed   bool
	locked   map[int]bool // movies with a request being sent
	searches map[int]*search
	seen     map[int64]time.Time // last sign of life of each action
	revision int                 // grows with each visible change
	queue    []radarr.QueueItem
	queueAt  time.Time
	batch    *Batch
}

// New starts the tracking of the actions left unfinished by the last run.
func New(client Radarr, st *store.Store, library Library, refresher Refresher, log *slog.Logger) *Service {
	return newService(client, st, library, refresher, log, 0)
}

func newService(client Radarr, st *store.Store, library Library, refresher Refresher, log *slog.Logger, poll time.Duration) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{client: client, store: st, library: library, refresher: refresher, log: log, ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), poll: poll, locked: map[int]bool{}, searches: map[int]*search{}, seen: map[int64]time.Time{}}
	s.wg.Go(s.track)
	return s
}

// Close waits for the requests being sent, so that their result is recorded.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
}

// Revision changes each time an action does.
func (s *Service) Revision() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision
}

// Grab downloads a release found by a search. acceptRejected is the explicit
// consent needed when Radarr rejects it.
func (s *Service) Grab(ctx context.Context, movieID int, releaseID string, acceptRejected bool) (store.Action, error) {
	return s.start(ctx, movieID, func() (store.Action, sendFunc, error) {
		rel, err := s.release(movieID, releaseID)
		if err != nil {
			return store.Action{}, nil, err
		}
		if !belongsTo(rel, movieID) {
			return store.Action{}, nil, ErrWrongMovie
		}
		if rel.Rejected && !acceptRejected {
			return store.Action{}, nil, ErrRejected
		}
		action := store.Action{Kind: store.ActionGrab, Release: rel.Title, Quality: rel.Quality.Quality.Name,
			SizeBytes: rel.Size, Indexer: rel.Indexer}
		return action, func(ctx context.Context, a *store.Action) error {
			a.State = store.StateWaiting
			err := s.client.GrabRelease(ctx, rel.GUID, rel.IndexerID)
			var status *radarr.StatusError
			if errors.As(err, &status) {
				switch status.Code {
				case http.StatusNotFound:
					s.forgetSearch(movieID)
					return fmt.Errorf("%w: %w", ErrExpired, err)
				case http.StatusConflict:
					return fmt.Errorf("%w: %w", ErrIndexer, err)
				}
			}
			return err
		}, nil
	})
}

// AutoSearch lets Radarr search and decide by itself.
func (s *Service) AutoSearch(ctx context.Context, movieID int) (store.Action, error) {
	return s.start(ctx, movieID, func() (store.Action, sendFunc, error) {
		return store.Action{Kind: store.ActionAutoSearch}, func(ctx context.Context, a *store.Action) error {
			a.State = store.StateSearching
			command, err := s.client.SearchMovie(ctx, movieID)
			a.CommandID = command.ID
			return err
		}, nil
	})
}

type sendFunc func(context.Context, *store.Action) error

// start runs the checks shared by every download, then sends the request once.
func (s *Service) start(ctx context.Context, movieID int, prepare func() (store.Action, sendFunc, error)) (store.Action, error) {
	none := store.Action{}
	if err := s.lock(movieID); err != nil {
		return none, err
	}
	defer s.unlock(movieID)
	// From here on, a closed browser tab must not interrupt anything.
	ctx = context.WithoutCancel(ctx)

	action, send, err := prepare()
	if err != nil {
		return none, err
	}
	analysis, err := s.library.Current(ctx)
	if err != nil {
		return none, err
	}
	report := analysis.Find(movieID)
	if report == nil {
		return none, ErrUnknownMovie
	}
	active, err := s.store.ActiveActions(ctx)
	if err != nil {
		return none, err
	}
	if slices.ContainsFunc(active, func(a store.Action) bool { return a.MovieID == movieID }) {
		return none, ErrBusy
	}
	queue, err := s.currentQueue(ctx, 0)
	if err != nil {
		return none, fmt.Errorf("%w: %w", ErrQueueUnavailable, err)
	}
	if len(ofMovie(queue, movieID)) > 0 {
		return none, ErrQueued
	}
	events, err := s.client.MovieHistory(ctx, movieID)
	if err != nil {
		return none, fmt.Errorf("%w: %w", ErrQueueUnavailable, err)
	}
	for _, e := range events {
		action.LastHistoryID = max(action.LastHistoryID, e.ID)
	}

	action.MovieID, action.MovieTitle, action.State = movieID, report.Movie.Title, store.StateSending
	action.Before = report.Summary()
	// Recorded first: a crash must not hide a request that was sent.
	if err := s.store.CreateAction(ctx, &action); err != nil {
		return none, err
	}
	log := s.log.With("action", action.ID, "film", action.MovieTitle, "type", action.Kind)

	sendErr := send(ctx, &action)
	switch {
	case sendErr == nil:
		log.Info("téléchargement demandé", "release", action.Release)
	case refused(sendErr):
		log.Warn("demande refusée", "erreur", sendErr)
		action.State, action.Message = store.StateFailed, userMessage(sendErr)
	default:
		// No answer: Radarr may have accepted. Never send again, only watch.
		log.Warn("réponse de Radarr perdue, suivi en cours", "erreur", sendErr)
		action.Message = "Radarr n'a pas répondu à temps : la demande a peut-être été acceptée"
		sendErr = nil
	}
	if action.Kind == store.ActionAutoSearch && action.CommandID == 0 && !action.State.Final() {
		action.State = store.StateWaiting // nothing to ask about the command
	}
	if err := s.store.UpdateAction(ctx, &action); err != nil {
		return none, err
	}
	s.changed(action.ID)
	return action, sendErr
}

// refused reports whether the error proves that nothing was started.
func refused(err error) bool {
	var status *radarr.StatusError
	if errors.As(err, &status) {
		// A reverse proxy answers this when Radarr is slow, not when it refuses.
		return status.Code != http.StatusBadGateway && status.Code != http.StatusGatewayTimeout
	}
	return errors.Is(err, radarr.ErrNotSent)
}

func userMessage(err error) string {
	for _, known := range []error{ErrExpired, ErrIndexer} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return err.Error()
}

func (s *Service) lock(movieID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrStopping
	}
	if s.locked[movieID] {
		return ErrBusy
	}
	s.locked[movieID] = true
	s.wg.Add(1)
	return nil
}

func (s *Service) unlock(movieID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.locked, movieID)
	s.wg.Done()
}

func (s *Service) isLocked(movieID int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locked[movieID]
}

func (s *Service) changed(actionID int64) {
	s.mu.Lock()
	s.revision++
	s.seen[actionID] = time.Now()
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// currentQueue returns the queue, reusing an answer younger than maxAge.
func (s *Service) currentQueue(ctx context.Context, maxAge time.Duration) ([]radarr.QueueItem, error) {
	s.mu.Lock()
	queue, at := s.queue, s.queueAt
	s.mu.Unlock()
	if !at.IsZero() && time.Since(at) < maxAge {
		return queue, nil
	}
	queue, err := s.client.Queue(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.queue, s.queueAt = queue, time.Now()
	s.mu.Unlock()
	return queue, nil
}

// InQueue reports whether Radarr is already downloading the movie, whoever
// asked for it.
func (s *Service) InQueue(ctx context.Context, movieID int) (bool, error) {
	queue, err := s.currentQueue(ctx, queueTTL)
	return len(ofMovie(queue, movieID)) > 0, err
}

func ofMovie(queue []radarr.QueueItem, movieID int) []radarr.QueueItem {
	var out []radarr.QueueItem
	for _, item := range queue {
		if item.MovieID != nil && *item.MovieID == movieID {
			out = append(out, item)
		}
	}
	return out
}

// track follows the active actions until they end. Without any, it sleeps and
// sends nothing to Radarr.
func (s *Service) track() {
	started, lastChange := time.Now(), time.Now()
	for {
		active, changed := s.tick(s.ctx, started)
		if changed {
			lastChange = time.Now()
		}
		var next <-chan time.Time
		if active {
			delay := slowPoll
			if time.Since(lastChange) < fastFor {
				delay = fastPoll
			}
			if s.poll > 0 {
				delay = s.poll
			}
			next = time.After(delay)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
			lastChange = time.Now()
		case <-next:
		}
	}
}

func (s *Service) tick(ctx context.Context, started time.Time) (active, changed bool) {
	actions, err := s.store.ActiveActions(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("suivi des téléchargements impossible", "erreur", err)
		}
		return true, false
	}
	if len(actions) == 0 {
		return false, false
	}
	queue, err := s.currentQueue(ctx, 0)
	if err != nil {
		// Radarr unreachable proves nothing: keep every state and try later.
		s.log.Debug("file de Radarr illisible", "erreur", err)
		return true, false
	}
	for _, a := range actions {
		if s.isLocked(a.MovieID) {
			continue // still being sent
		}
		next, err := s.observe(ctx, a, ofMovie(queue, a.MovieID), started)
		if err != nil {
			s.log.Debug("suivi reporté", "action", a.ID, "erreur", err)
			continue
		}
		if reflect.DeepEqual(next, a) {
			continue
		}
		if err := s.store.UpdateAction(ctx, &next); err != nil {
			s.log.Error("suivi non enregistré", "action", a.ID, "erreur", err)
			continue
		}
		changed = true
		s.mu.Lock()
		s.revision++
		if next.State.Final() {
			delete(s.seen, a.ID)
		}
		s.mu.Unlock()
		if next.State != a.State {
			s.log.Info("téléchargement", "action", a.ID, "film", a.MovieTitle, "etat", next.State, "message", next.Message)
		}
	}
	return true, changed
}

func (s *Service) observe(ctx context.Context, a store.Action, queue []radarr.QueueItem, started time.Time) (store.Action, error) {
	o := observation{queue: queue, commandDone: true}
	// The command is read before the history: once it is finished, every grab it
	// made is already recorded.
	if a.Kind == store.ActionAutoSearch && a.DownloadID == "" {
		if a.CommandID == 0 { // answer lost: give the search some time
			o.commandDone = time.Since(a.CreatedAt) > unconfirmedLimit
		} else {
			command, err := s.client.Command(ctx, a.CommandID)
			var status *radarr.StatusError
			forgotten := errors.As(err, &status) && status.Code == http.StatusNotFound // Radarr restarted
			if err != nil && !forgotten {
				return a, err
			}
			o.commandDone = forgotten || command.Finished()
		}
	}
	var err error
	if o.events, err = s.client.MovieHistory(ctx, a.MovieID); err != nil {
		return a, err
	}

	s.mu.Lock()
	if len(queue) > 0 {
		s.seen[a.ID] = time.Now()
	}
	last := s.seen[a.ID]
	s.mu.Unlock()
	// After a restart, Radarr and this application both need time to catch up.
	if last.Before(started) {
		last = started
	}
	o.silence = time.Since(last)

	next := advance(a, o)
	if next.State == store.StateImported {
		return s.analyseImport(ctx, a, next)
	}
	return next, nil
}

// analyseImport audits the new file, for the before/after comparison.
func (s *Service) analyseImport(ctx context.Context, before, next store.Action) (store.Action, error) {
	err := s.refresher.RefreshMovie(ctx, next.MovieID)
	if errors.Is(err, scan.ErrScanRunning) {
		before.State, before.Message, before.Progress = store.StateImporting, "importé, analyse après le scan en cours", 1
		return before, nil
	}
	if ctx.Err() != nil {
		return before, ctx.Err()
	}
	if err != nil {
		s.log.Warn("film importé mais non réanalysé", "action", next.ID, "erreur", err)
		next.Message = "importé, mais l'analyse du nouveau fichier a échoué : lancer un scan"
		return next, nil
	}
	s.library.Invalidate()
	analysis, err := s.library.Current(ctx)
	if err != nil {
		return before, err
	}
	if report := analysis.Find(next.MovieID); report != nil {
		next.After = report.Summary()
	}
	return next, nil
}
