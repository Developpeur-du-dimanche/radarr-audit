package download

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/radarr"
)

const (
	// Radarr forgets the results of a search after 30 minutes.
	releaseTTL = 30 * time.Minute
	// Each search queries every indexer: avoid being banned.
	maxSearches = 2
)

type search struct {
	running    bool
	err        error
	startedAt  time.Time
	candidates []Candidate
	// releases maps the opaque ids given to the browser to the Radarr results,
	// whose guid must stay on the server.
	releases map[string]radarr.Release
}

func (s *search) expired(now time.Time) bool { return now.Sub(s.startedAt) >= releaseTTL }

// Candidate is a release and what it would change for the movie.
type Candidate struct {
	ID         string // opaque
	Release    radarr.Release
	Selectable bool // false when Radarr links it to another movie
	Comparison audit.Comparison
}

// Search is the state of the interactive search of one movie.
type Search struct {
	Running    bool
	Err        error
	StartedAt  time.Time
	ExpiresAt  time.Time
	Candidates []Candidate
}

// StartSearch launches an interactive search in the background. Poll it with
// SearchState: a search can outlast the timeout of a reverse proxy.
func (s *Service) StartSearch(ctx context.Context, movieID int) error {
	analysis, err := s.library.Current(ctx)
	if err != nil {
		return err
	}
	report := analysis.Find(movieID)
	if report == nil {
		return ErrUnknownMovie
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrStopping
	}
	running := 0
	for id, old := range s.searches {
		if old.running {
			running++
		} else if old.expired(time.Now()) {
			delete(s.searches, id)
		}
	}
	if current := s.searches[movieID]; current != nil && current.running {
		return nil // same search, asked twice
	}
	if running >= maxSearches {
		return ErrTooManySearches
	}
	current := &search{running: true, startedAt: time.Now()}
	s.searches[movieID] = current
	s.wg.Go(func() {
		found, err := s.client.SearchReleases(s.ctx, movieID)
		candidates, releases := make([]Candidate, 0, len(found)), make(map[string]radarr.Release, len(found))
		for _, rel := range found {
			c := Candidate{ID: rand.Text(), Release: rel, Selectable: belongsTo(rel, movieID),
				Comparison: report.CompareRelease(rel, s.library.Settings())}
			candidates = append(candidates, c)
			releases[c.ID] = rel
		}
		// Radarr already sorts by preference: only bring forward what fixes
		// something.
		slices.SortStableFunc(candidates, func(a, b Candidate) int { return a.order() - b.order() })
		if err != nil {
			s.log.Warn("recherche de releases échouée", "film", report.Movie.Title, "erreur", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		current.running, current.err, current.candidates, current.releases = false, err, candidates, releases
	})
	return nil
}

func (c Candidate) order() int {
	switch {
	case !c.Selectable:
		return 2
	case c.Comparison.Recommended():
		return 0
	}
	return 1
}

// belongsTo guards against downloading another movie. Radarr versions without
// mappedMovieId only say that the download is allowed.
func belongsTo(rel radarr.Release, movieID int) bool {
	if rel.MappedMovieID != nil {
		return *rel.MappedMovieID == movieID
	}
	return rel.DownloadAllowed
}

// SearchState returns the last search of a movie, or nil if there is none or if
// it has expired.
func (s *Service) SearchState(movieID int) *Search {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.searches[movieID]
	if current == nil || (!current.running && current.expired(time.Now())) {
		return nil
	}
	return &Search{Running: current.running, Err: current.err, StartedAt: current.startedAt,
		ExpiresAt: current.startedAt.Add(releaseTTL), Candidates: current.candidates}
}

func (s *Service) release(movieID int, id string) (radarr.Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.searches[movieID]
	if current == nil || current.running || current.expired(time.Now()) {
		return radarr.Release{}, ErrExpired
	}
	rel, ok := current.releases[id]
	if !ok {
		return radarr.Release{}, ErrExpired
	}
	return rel, nil
}

func (s *Service) forgetSearch(movieID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.searches, movieID)
}
