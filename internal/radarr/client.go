// Package radarr is a typed HTTP client for the Radarr v3 API. It holds no
// business logic.
package radarr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	maxConcurrent  = 4
	getAttempts    = 3
	defaultTimeout = 90 * time.Second
	defaultBackoff = 500 * time.Millisecond

	// HistoryPageSize is the page size used for the full history.
	HistoryPageSize = 1000
)

// StatusError is returned when Radarr answers with an unexpected status. The
// response body is left out because it may echo sensitive values.
type StatusError struct {
	Path string
	Code int
}

func (e *StatusError) Error() string {
	hint := ""
	switch {
	case e.Code == http.StatusUnauthorized || e.Code == http.StatusForbidden:
		hint = " : clé API refusée"
	case e.Code == http.StatusNotFound:
		hint = " : vérifier RADARR_URL et son sous-chemin"
	case e.Code >= 300 && e.Code < 400:
		hint = " : redirection non suivie, vérifier RADARR_URL (http/https, sous-chemin)"
	}
	return fmt.Sprintf("radarr %s: statut HTTP %d%s", e.Path, e.Code, hint)
}

// Client talks to one Radarr instance. It is safe for concurrent use.
type Client struct {
	base    *url.URL
	apiKey  string
	http    *http.Client
	slots   chan struct{}
	backoff time.Duration
}

// New returns a client for the instance at base, which may have a sub-path.
func New(base *url.URL, apiKey string) *Client {
	return &Client{
		base:   base,
		apiKey: apiKey,
		http: &http.Client{
			Timeout: defaultTimeout,
			// Following a redirect would send X-Api-Key to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		slots:   make(chan struct{}, maxConcurrent),
		backoff: defaultBackoff,
	}
}

// Status is the connection test.
func (c *Client) Status(ctx context.Context) (SystemStatus, error) {
	return getJSON[SystemStatus](ctx, c, "/api/v3/system/status", nil)
}

// Movies lists every movie.
func (c *Client) Movies(ctx context.Context) ([]Movie, error) {
	return getJSON[[]Movie](ctx, c, "/api/v3/movie", nil)
}

// MovieFiles returns the files of the given movies, with custom format scores.
func (c *Client) MovieFiles(ctx context.Context, movieIDs []int) ([]MovieFile, error) {
	if len(movieIDs) == 0 {
		return nil, nil
	}
	query := url.Values{}
	for _, id := range movieIDs {
		query.Add("movieId", strconv.Itoa(id))
	}
	return getJSON[[]MovieFile](ctx, c, "/api/v3/moviefile", query)
}

// QualityProfiles lists every quality profile.
func (c *Client) QualityProfiles(ctx context.Context) ([]QualityProfile, error) {
	return getJSON[[]QualityProfile](ctx, c, "/api/v3/qualityprofile", nil)
}

// Tags lists every tag.
func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	return getJSON[[]Tag](ctx, c, "/api/v3/tag", nil)
}

// HistoryPage returns one page (starting at 1) of the history, oldest first,
// and the total number of records.
func (c *Client) HistoryPage(ctx context.Context, page int) ([]HistoryRecord, int, error) {
	query := url.Values{
		"page":          {strconv.Itoa(page)},
		"pageSize":      {strconv.Itoa(HistoryPageSize)},
		"sortKey":       {"date"},
		"sortDirection": {"ascending"},
	}
	out, err := getJSON[historyPage](ctx, c, "/api/v3/history", query)
	return out.Records, out.TotalRecords, err
}

// HistorySince returns the events dated at or after since.
func (c *Client) HistorySince(ctx context.Context, since time.Time) ([]HistoryRecord, error) {
	query := url.Values{"date": {since.UTC().Format(time.RFC3339)}}
	return getJSON[[]HistoryRecord](ctx, c, "/api/v3/history/since", query)
}

func getJSON[T any](ctx context.Context, c *Client, path string, query url.Values) (T, error) {
	var out T
	err := c.get(ctx, path, query, &out)
	return out, err
}

// get performs a GET with retries on network errors and 5xx. Only GET may be
// retried: repeating a POST could trigger a second download.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	var err error
	for attempt := range getAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("radarr %s: %w", path, ctx.Err())
			case <-time.After(c.backoff << (attempt - 1)):
			}
		}
		var retry bool
		if retry, err = c.getOnce(ctx, path, query, out); err == nil || !retry || ctx.Err() != nil {
			return err
		}
	}
	return fmt.Errorf("après %d essais : %w", getAttempts, err)
}

func (c *Client) getOnce(ctx context.Context, path string, query url.Values, out any) (retry bool, err error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return false, fmt.Errorf("radarr %s: %w", path, ctx.Err())
	}

	target := *c.base
	target.Path += path
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return false, fmt.Errorf("radarr %s: %w", path, err)
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		// Drop the *url.Error wrapper: it repeats a very long query string.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return true, fmt.Errorf("radarr %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode >= 500, &StatusError{Path: path, Code: resp.StatusCode}
	}
	// Read first, so that a truncated body (retried) is not confused with an
	// invalid one (not retried).
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return true, fmt.Errorf("radarr %s: lecture de la réponse : %w", path, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("radarr %s: réponse JSON inattendue : %w", path, err)
	}
	return false, nil
}
