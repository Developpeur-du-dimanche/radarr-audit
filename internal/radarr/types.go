package radarr

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Only the fields the application uses are declared. Names follow the Radarr
// v3 OpenAPI document.

type SystemStatus struct {
	AppName string `json:"appName"`
	Version string `json:"version"`
}

type Language struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Quality struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Resolution int    `json:"resolution"`
	Modifier   string `json:"modifier"`
}

type Revision struct {
	Version  int  `json:"version"`
	Real     int  `json:"real"`
	IsRepack bool `json:"isRepack"`
}

type QualityModel struct {
	Quality  Quality  `json:"quality"`
	Revision Revision `json:"revision"`
}

type CustomFormat struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Movie deliberately has no movieFile field: the custom format score nested in
// GET /movie is wrong. Use MovieFiles instead.
type Movie struct {
	ID               int       `json:"id"`
	Title            string    `json:"title"`
	OriginalTitle    string    `json:"originalTitle"`
	SortTitle        string    `json:"sortTitle"`
	OriginalLanguage *Language `json:"originalLanguage"`
	Year             int       `json:"year"`
	Runtime          int       `json:"runtime"` // minutes, 0 when unknown
	QualityProfileID int       `json:"qualityProfileId"`
	HasFile          bool      `json:"hasFile"`
	MovieFileID      int       `json:"movieFileId"`
	Monitored        bool      `json:"monitored"`
	TitleSlug        string    `json:"titleSlug"`
	TmdbID           int       `json:"tmdbId"`
	Tags             []int     `json:"tags"`
	Genres           []string  `json:"genres"`
	RootFolderPath   string    `json:"rootFolderPath"`
	Added            time.Time `json:"added"`
}

type Tag struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type MovieFile struct {
	ID                  int            `json:"id"`
	MovieID             int            `json:"movieId"`
	RelativePath        string         `json:"relativePath"`
	Size                int64          `json:"size"`
	DateAdded           time.Time      `json:"dateAdded"`
	SceneName           string         `json:"sceneName"`
	ReleaseGroup        string         `json:"releaseGroup"`
	Edition             string         `json:"edition"`
	Languages           []Language     `json:"languages"`
	Quality             QualityModel   `json:"quality"`
	CustomFormats       []CustomFormat `json:"customFormats"`
	CustomFormatScore   *int           `json:"customFormatScore"`
	QualityCutoffNotMet bool           `json:"qualityCutoffNotMet"`
	MediaInfo           *MediaInfo     `json:"mediaInfo"`
}

// MediaInfo exposes both the per-stream lists and the older flat audio fields:
// Radarr versions that predate audioStreams only send the latter.
type MediaInfo struct {
	VideoCodec            string           `json:"videoCodec"`
	VideoBitrate          int64            `json:"videoBitrate"`
	VideoBitDepth         int              `json:"videoBitDepth"`
	VideoFps              float64          `json:"videoFps"`
	VideoDynamicRange     string           `json:"videoDynamicRange"`
	VideoDynamicRangeType string           `json:"videoDynamicRangeType"`
	Resolution            string           `json:"resolution"` // "1920x800"
	RunTime               string           `json:"runTime"`    // "1:52:03" or "52:03"
	ScanType              string           `json:"scanType"`
	AudioStreams          []AudioStream    `json:"audioStreams"`
	SubtitleStreams       []SubtitleStream `json:"subtitleStreams"`

	AudioBitrate   int64   `json:"audioBitrate"`
	AudioChannels  float64 `json:"audioChannels"`
	AudioCodec     string  `json:"audioCodec"`
	AudioLanguages string  `json:"audioLanguages"` // "fre/eng"
	Subtitles      string  `json:"subtitles"`      // "fre/eng"
}

type AudioStream struct {
	Language string  `json:"language"`
	Codec    string  `json:"codec"`
	Bitrate  int64   `json:"bitrate"`
	Channels float64 `json:"channels"`
	Title    string  `json:"title"`
}

type SubtitleStream struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Forced   bool   `json:"forced"`
}

type QualityProfile struct {
	ID                int                  `json:"id"`
	Name              string               `json:"name"`
	UpgradeAllowed    bool                 `json:"upgradeAllowed"`
	Cutoff            int                  `json:"cutoff"`
	Items             []QualityProfileItem `json:"items"`
	MinFormatScore    int                  `json:"minFormatScore"`
	CutoffFormatScore int                  `json:"cutoffFormatScore"`
	Language          *Language            `json:"language"`
}

// QualityProfileItem is either a single quality or a named group of qualities.
type QualityProfileItem struct {
	ID      int                  `json:"id"`
	Name    string               `json:"name"`
	Quality *Quality             `json:"quality"`
	Items   []QualityProfileItem `json:"items"`
	Allowed bool                 `json:"allowed"`
}

type historyPage struct {
	Page         int             `json:"page"`
	PageSize     int             `json:"pageSize"`
	TotalRecords int             `json:"totalRecords"`
	Records      []HistoryRecord `json:"records"`
}

// HistoryRecord leaves out the top-level customFormatScore on purpose: Radarr
// recomputes it with the current profile. The score frozen at the time of the
// event is Data["customformatscore"].
type HistoryRecord struct {
	ID          int          `json:"id"`
	MovieID     int          `json:"movieId"`
	SourceTitle string       `json:"sourceTitle"`
	Quality     QualityModel `json:"quality"`
	Languages   []Language   `json:"languages"`
	Date        time.Time    `json:"date"`
	DownloadID  string       `json:"downloadId"`
	EventType   string       `json:"eventType"`
	Data        HistoryData  `json:"data"`
}

// HistoryData holds the event details, keyed in lower case.
//
// Radarr stores downloadUrl, guid and nzbInfoUrl there, which may contain a
// tracker passkey. Decoding therefore works from an allow list, so that those
// values never exist anywhere else in the application.
type HistoryData map[string]string

var historyDataKeys = map[string]bool{
	"age":                true,
	"customformatscore":  true,
	"downloadclient":     true,
	"downloadclientname": true,
	"fileid":             true,
	"indexer":            true,
	"indexerid":          true,
	"message":            true,
	"protocol":           true,
	"publisheddate":      true,
	"reason":             true,
	"releasegroup":       true,
	"releasesource":      true,
	"size":               true,
}

// Messages come from indexers and download clients, which may quote a URL.
var embeddedURL = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|magnet:)\S+`)

func redact(s string) string { return embeddedURL.ReplaceAllString(s, "[URL masquée]") }

// Message is a text written by Radarr, an indexer or a download client. URLs
// are removed while decoding.
type Message string

func (m *Message) UnmarshalJSON(raw []byte) error {
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	*m = ""
	if s != nil {
		*m = Message(redact(*s))
	}
	return nil
}

// Secret is a value that is masked wherever it is printed, logged or encoded.
// A release guid often contains a tracker passkey.
type Secret string

func (Secret) String() string               { return "[masqué]" }
func (Secret) GoString() string             { return "[masqué]" }
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"[masqué]"`), nil }

// Reveal returns the actual value.
func (s Secret) Reveal() string { return string(s) }

// Release is a search result. downloadUrl, magnetUrl, infoUrl and commentUrl are
// not declared on purpose: they may contain a passkey.
type Release struct {
	GUID              Secret         `json:"guid"`
	IndexerID         int            `json:"indexerId"`
	Indexer           string         `json:"indexer"`
	Title             string         `json:"title"`
	Quality           QualityModel   `json:"quality"`
	CustomFormats     []CustomFormat `json:"customFormats"`
	CustomFormatScore int            `json:"customFormatScore"`
	Languages         []Language     `json:"languages"`
	Size              int64          `json:"size"`
	AgeHours          float64        `json:"ageHours"`
	Seeders           *int           `json:"seeders"`
	Leechers          *int           `json:"leechers"`
	Protocol          string         `json:"protocol"` // torrent | usenet
	Rejected          bool           `json:"rejected"`
	Rejections        []Message      `json:"rejections"`
	MappedMovieID     *int           `json:"mappedMovieId"` // movie recognised by Radarr
	DownloadAllowed   bool           `json:"downloadAllowed"`
}

type queuePage struct {
	TotalRecords int         `json:"totalRecords"`
	Records      []QueueItem `json:"records"`
}

type QueueItem struct {
	ID                    int             `json:"id"`
	MovieID               *int            `json:"movieId"`
	Title                 string          `json:"title"`
	DownloadID            string          `json:"downloadId"`
	Status                string          `json:"status"`
	TrackedDownloadStatus string          `json:"trackedDownloadStatus"`
	TrackedDownloadState  string          `json:"trackedDownloadState"`
	StatusMessages        []StatusMessage `json:"statusMessages"`
	ErrorMessage          Message         `json:"errorMessage"`
	Size                  float64         `json:"size"`
	SizeLeft              float64         `json:"sizeleft"`
}

type StatusMessage struct {
	Title    Message   `json:"title"`
	Messages []Message `json:"messages"`
}

type Command struct {
	ID     int    `json:"id"`
	Status string `json:"status"` // queued, started, completed, failed, aborted, cancelled, orphaned
}

// Finished reports whether the command will not run any further.
func (c Command) Finished() bool { return c.Status != "queued" && c.Status != "started" }

func (d *HistoryData) UnmarshalJSON(raw []byte) error {
	var all map[string]*string
	if err := json.Unmarshal(raw, &all); err != nil {
		return err
	}
	out := make(HistoryData, len(all))
	for key, value := range all {
		key = strings.ToLower(key)
		if value != nil && *value != "" && historyDataKeys[key] {
			out[key] = redact(*value)
		}
	}
	*d = out
	return nil
}
