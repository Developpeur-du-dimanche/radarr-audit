// Package radarr is a typed HTTP client for the Radarr v3 API. It holds no
// business logic.
package radarr

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	maxConcurrent  = 4
	getAttempts    = 3
	defaultTimeout = 90 * time.Second
	searchTimeout  = 120 * time.Second // an interactive search queries every indexer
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

// Movie returns one movie.
func (c *Client) Movie(ctx context.Context, id int) (Movie, error) {
	return getJSON[Movie](ctx, c, "/api/v3/movie/"+strconv.Itoa(id), nil)
}

// MovieHistory returns every event of one movie.
func (c *Client) MovieHistory(ctx context.Context, movieID int) ([]HistoryRecord, error) {
	return getJSON[[]HistoryRecord](ctx, c, "/api/v3/history/movie", url.Values{"movieId": {strconv.Itoa(movieID)}})
}

// Queue returns the whole download queue, except items without a known movie.
func (c *Client) Queue(ctx context.Context) ([]QueueItem, error) {
	var out []QueueItem
	for page := 1; ; page++ {
		got, err := getJSON[queuePage](ctx, c, "/api/v3/queue", url.Values{
			"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(HistoryPageSize)}, "includeMovie": {"false"},
		})
		if err != nil {
			return nil, err
		}
		out = append(out, got.Records...)
		if len(got.Records) == 0 || page*HistoryPageSize >= got.TotalRecords {
			return out, nil
		}
	}
}

// SearchReleases runs an interactive search on the indexers. It is never
// retried: each attempt counts against the indexer limits.
func (c *Client) SearchReleases(ctx context.Context, movieID int) ([]Release, error) {
	var out []Release
	_, err := c.do(ctx, request{method: http.MethodGet, path: "/api/v3/release", timeout: searchTimeout,
		query: url.Values{"movieId": {strconv.Itoa(movieID)}}}, &out)
	return out, err
}

// GrabRelease asks Radarr to download a release found by SearchReleases.
func (c *Client) GrabRelease(ctx context.Context, guid Secret, indexerID int) error {
	return c.post(ctx, "/api/v3/release", map[string]any{"guid": guid.Reveal(), "indexerId": indexerID}, nil)
}

// SearchMovie starts the automatic search of one movie.
func (c *Client) SearchMovie(ctx context.Context, movieID int) (Command, error) {
	var out Command
	err := c.post(ctx, "/api/v3/command", map[string]any{"name": "MoviesSearch", "movieIds": []int{movieID}}, &out)
	return out, err
}

// Command returns the state of a command.
func (c *Client) Command(ctx context.Context, id int) (Command, error) {
	return getJSON[Command](ctx, c, "/api/v3/command/"+strconv.Itoa(id), nil)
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
		if retry, err = c.do(ctx, request{method: http.MethodGet, path: path, query: query}, out); err == nil || !retry || ctx.Err() != nil {
			return err
		}
	}
	return fmt.Errorf("après %d essais : %w", getAttempts, err)
}

// ErrNotSent wraps the errors that prove Radarr never received the request.
var ErrNotSent = errors.New("requête non envoyée")

// post sends a request once. NEVER retry it: Radarr may have acted on it even
// when the answer was lost.
func (c *Client) post(ctx context.Context, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("radarr %s: %w: %w", path, ErrNotSent, err)
	}
	_, err = c.do(ctx, request{method: http.MethodPost, path: path, body: payload}, out)
	return err
}

type request struct {
	method, path string
	query        url.Values
	body         []byte
	timeout      time.Duration // 0 = defaultTimeout
}

// do sends one request. retry tells whether a GET is worth repeating.
func (c *Client) do(ctx context.Context, r request, out any) (retry bool, err error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return false, fmt.Errorf("radarr %s: %w: %w", r.path, ErrNotSent, ctx.Err())
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.timeout, defaultTimeout))
	defer cancel()

	target := *c.base
	target.Path += r.path
	target.RawQuery = r.query.Encode()
	req, err := http.NewRequestWithContext(ctx, r.method, target.String(), bytes.NewReader(r.body))
	if err != nil {
		return false, fmt.Errorf("radarr %s: %w: %w", r.path, ErrNotSent, err)
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// Drop the *url.Error wrapper: it repeats a very long query string.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		var netErr *net.OpError
		if errors.As(err, &netErr) && netErr.Op == "dial" {
			err = fmt.Errorf("%w: %w", ErrNotSent, err)
		}
		return true, fmt.Errorf("radarr %s: %w", r.path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode >= 500, &StatusError{Path: r.path, Code: resp.StatusCode}
	}
	if out == nil {
		return false, nil
	}
	// Read first, so that a truncated body (retried) is not confused with an
	// invalid one (not retried).
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return true, fmt.Errorf("radarr %s: lecture de la réponse : %w", r.path, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("radarr %s: réponse JSON inattendue : %w", r.path, err)
	}
	return false, nil
}
