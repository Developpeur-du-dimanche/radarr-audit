// Package scan reads the Radarr library and stores it. A scan is read-only: the
// Radarr interface below exposes nothing that could write or query an indexer.
package scan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

const (
	fileBatchSize  = 100
	historyOverlap = time.Hour
	closeTimeout   = 5 * time.Second
)

// Radarr is the read-only subset of the client used by a scan.
type Radarr interface {
	Status(ctx context.Context) (radarr.SystemStatus, error)
	Movies(ctx context.Context) ([]radarr.Movie, error)
	MovieFiles(ctx context.Context, movieIDs []int) ([]radarr.MovieFile, error)
	Tags(ctx context.Context) ([]radarr.Tag, error)
	Movie(ctx context.Context, id int) (radarr.Movie, error)
	MovieHistory(ctx context.Context, movieID int) ([]radarr.HistoryRecord, error)
	QualityProfiles(ctx context.Context) ([]radarr.QualityProfile, error)
	HistoryPage(ctx context.Context, page int) ([]radarr.HistoryRecord, int, error)
	HistorySince(ctx context.Context, since time.Time) ([]radarr.HistoryRecord, error)
}

type Phase string

const (
	PhaseConnecting Phase = "connecting"
	PhaseHistory    Phase = "history"
	PhaseMovies     Phase = "movies"
	PhaseFiles      Phase = "files"
	PhaseSaving     Phase = "saving"
)

// Progress describes the running scan. Total is 0 when not known yet.
type Progress struct {
	ScanID    int64
	StartedAt time.Time
	Phase     Phase
	Done      int
	Total     int
}

// Scanner runs at most one scan at a time.
type Scanner struct {
	client Radarr
	store  *store.Store
	source string
	log    *slog.Logger

	ctx    context.Context // lifetime of the background scans
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	current *Progress
}

// New returns a scanner. source identifies the Radarr instance.
func New(client Radarr, st *store.Store, source string, log *slog.Logger) *Scanner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Scanner{client: client, store: st, source: source, log: log, ctx: ctx, cancel: cancel}
}

// Close cancels the running scan and waits for it to stop.
func (s *Scanner) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
}

// Current returns the progress of the running scan, or nil.
func (s *Scanner) Current() *Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	p := *s.current
	return &p
}

// Start launches a scan in the background. If one is already running, it is
// returned with started = false. full forces a complete read of the history.
func (s *Scanner) Start(ctx context.Context, full bool) (p Progress, started bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Progress{}, false, errors.New("application en cours d'arrêt")
	}
	if s.current != nil {
		return *s.current, false, nil
	}
	now := time.Now()
	id, err := s.store.BeginScan(ctx, now)
	if err != nil {
		return Progress{}, false, err
	}
	s.current = &Progress{ScanID: id, StartedAt: now, Phase: PhaseConnecting}
	s.wg.Go(func() { s.run(id, now, full) })
	return *s.current, true, nil
}

func (s *Scanner) run(id int64, startedAt time.Time, full bool) {
	log := s.log.With("scan", id)
	log.Info("scan démarré")
	snap, err := s.collect(s.ctx, full)
	if err == nil {
		s.progress(PhaseSaving, 0, 0)
		err = s.store.CompleteScan(s.ctx, id, time.Now(), snap)
	}
	if err != nil {
		reason := err.Error()
		if s.ctx.Err() != nil {
			reason = "interrompu par l'arrêt de l'application"
		}
		log.Error("scan échoué, le résultat précédent est conservé", "erreur", reason)
		// Must be recorded even though s.ctx may be cancelled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), closeTimeout)
		defer cancel()
		if err := s.store.FailScan(ctx, id, time.Now(), reason); err != nil {
			log.Error("clôture du scan impossible", "erreur", err)
		}
	} else {
		log.Info("scan terminé", "films", len(snap.Movies), "fichiers", len(snap.Files),
			"evenements_lus", len(snap.History), "historique", snap.HistoryMode, "duree", time.Since(startedAt).Round(time.Millisecond))
	}
	s.mu.Lock()
	s.current = nil
	s.mu.Unlock()
}

func (s *Scanner) progress(phase Phase, done, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current.Phase, s.current.Done, s.current.Total = phase, done, total
}

func (s *Scanner) collect(ctx context.Context, full bool) (store.Snapshot, error) {
	snap := store.Snapshot{Source: s.source}
	status, err := s.client.Status(ctx)
	if err != nil {
		return snap, fmt.Errorf("connexion à Radarr : %w", err)
	}
	snap.RadarrVersion = status.Version

	// History comes before the movies: an event read here then always has its
	// movie in the list, unless that movie was deleted meanwhile.
	if err := s.collectHistory(ctx, full, &snap); err != nil {
		return snap, fmt.Errorf("lecture de l'historique : %w", err)
	}

	s.progress(PhaseMovies, 0, 0)
	profiles, err := s.client.QualityProfiles(ctx)
	if err != nil {
		return snap, fmt.Errorf("lecture des profils : %w", err)
	}
	snap.Profiles = mapSlice(profiles, mapProfile)
	tags, err := s.client.Tags(ctx)
	if err != nil {
		return snap, fmt.Errorf("lecture des tags : %w", err)
	}
	snap.Tags = mapSlice(tags, func(t radarr.Tag) store.Tag { return store.Tag{ID: t.ID, Label: t.Label} })
	movies, err := s.client.Movies(ctx)
	if err != nil {
		return snap, fmt.Errorf("lecture des films : %w", err)
	}
	snap.Movies = mapSlice(movies, mapMovie)

	if snap.Files, err = s.collectFiles(ctx, movies, func(done, total int) { s.progress(PhaseFiles, done, total) }); err != nil {
		return snap, fmt.Errorf("lecture des fichiers : %w", err)
	}
	return snap, nil
}

func (s *Scanner) collectHistory(ctx context.Context, full bool, snap *store.Snapshot) error {
	s.progress(PhaseHistory, 0, 0)
	if !full {
		cursor, err := s.store.HistoryCursor(ctx, s.source)
		if err != nil {
			return err
		}
		if !cursor.IsZero() {
			records, err := s.client.HistorySince(ctx, cursor.Add(-historyOverlap))
			if err != nil {
				return err
			}
			snap.History = mapSlice(records, mapHistory)
			snap.HistoryMode, snap.HistoryComplete = store.HistoryIncremental, true
			return nil
		}
	}

	seen := make(map[int]bool)
	total := 0
	for page := 1; ; page++ {
		records, pageTotal, err := s.client.HistoryPage(ctx, page)
		if err != nil {
			return err
		}
		total = pageTotal
		for _, r := range records {
			if !seen[r.ID] {
				seen[r.ID] = true
				snap.History = append(snap.History, mapHistory(r))
			}
		}
		s.progress(PhaseHistory, len(seen), total)
		if len(records) == 0 || page*radarr.HistoryPageSize >= total {
			break
		}
	}
	snap.HistoryMode = store.HistoryFull
	// Deleting a movie during the read shifts the pages and hides some events.
	snap.HistoryComplete = len(seen) >= total
	if !snap.HistoryComplete {
		s.log.Warn("historique incomplet, il sera relu en entier au prochain scan", "lus", len(seen), "attendus", total)
	}
	return nil
}

// collectFiles reads the files in batches. The client bounds concurrency.
func (s *Scanner) collectFiles(ctx context.Context, movies []radarr.Movie, progress func(done, total int)) ([]store.MovieFile, error) {
	currentFile := make(map[int]int) // movie id -> file id
	var ids []int
	for _, m := range movies {
		if m.HasFile || m.MovieFileID > 0 {
			currentFile[m.ID] = m.MovieFileID
			ids = append(ids, m.ID)
		}
	}
	progress(0, len(ids))

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		done   int
		byFilm = make(map[int]radarr.MovieFile, len(ids))
	)
	for start := 0; start < len(ids); start += fileBatchSize {
		batch := ids[start:min(start+fileBatchSize, len(ids))]
		wg.Go(func() {
			files, err := s.client.MovieFiles(ctx, batch)
			if err != nil {
				cancel(err) // the first error wins and stops the other batches
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, f := range files {
				want, known := currentFile[f.MovieID]
				old, exists := byFilm[f.MovieID]
				// A movie normally has one file. Otherwise keep the one Radarr
				// points to, then the newest.
				if known && (!exists || f.ID == want || (old.ID != want && f.ID > old.ID)) {
					byFilm[f.MovieID] = f
				}
			}
			done += len(batch)
			progress(done, len(ids))
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}

	out := make([]store.MovieFile, 0, len(byFilm))
	for _, id := range ids {
		if f, ok := byFilm[id]; ok {
			out = append(out, mapFile(f))
		}
	}
	if missing := len(ids) - len(out); missing > 0 {
		s.log.Warn("fichiers disparus pendant le scan", "films", missing)
	}
	return out, nil
}
