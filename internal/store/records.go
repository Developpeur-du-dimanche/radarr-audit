package store

import (
	"slices"
	"time"
)

// Snapshot is everything one scan writes, in a single transaction.
type Snapshot struct {
	Source        string // Radarr URL
	RadarrVersion string
	Profiles      []QualityProfile
	Tags          []Tag
	Movies        []Movie
	Files         []MovieFile
	History       []HistoryEvent
	HistoryMode   HistoryMode
	// HistoryComplete is false when events may be missing: the next scan then
	// reads the full history again.
	HistoryComplete bool
}

type HistoryMode string

const (
	HistoryFull        HistoryMode = "full"        // replaces the stored history
	HistoryIncremental HistoryMode = "incremental" // upserts into it
)

type Quality struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Resolution int    `json:"resolution"`
	Modifier   string `json:"modifier"`
	Version    int    `json:"version,omitempty"`
	Real       int    `json:"real,omitempty"`
	Repack     bool   `json:"repack,omitempty"`
}

type QualityProfile struct {
	ID                int
	Name              string
	UpgradeAllowed    bool
	Cutoff            int // id of a quality or of a group
	MinFormatScore    int
	CutoffFormatScore int
	Language          string
	Items             []ProfileItem
}

// ProfileItem is a single quality, or a group when Qualities has several.
type ProfileItem struct {
	ID        int       `json:"id"` // quality or group id, comparable to Cutoff
	Name      string    `json:"name"`
	Allowed   bool      `json:"allowed"`
	Qualities []Quality `json:"qualities"`
}

type Movie struct {
	ID               int
	Title            string
	OriginalTitle    string
	SortTitle        string
	OriginalLanguage string
	Year             int
	RuntimeMinutes   int // 0 = unknown
	QualityProfileID int
	Monitored        bool
	TitleSlug        string
	TmdbID           int
	Tags             []int
	Genres           []string
	RootFolder       string
	AddedAt          time.Time
}

type Tag struct {
	ID    int
	Label string
}

type MovieFile struct {
	ID                  int
	MovieID             int
	RelativePath        string
	SizeBytes           int64
	AddedAt             time.Time
	SceneName           string
	ReleaseGroup        string
	Edition             string
	Languages           []string
	Quality             Quality
	CustomFormats       []string
	CustomFormatScore   *int // nil = not provided
	QualityCutoffNotMet bool
	MediaInfo           *MediaInfo // nil = never analysed by Radarr
}

// MediaInfo uses 0 and "" for unknown values.
type MediaInfo struct {
	VideoCodec       string          `json:"videoCodec"`
	VideoBitrate     int64           `json:"videoBitrate"`
	VideoBitDepth    int             `json:"videoBitDepth"`
	VideoFps         float64         `json:"videoFps"`
	DynamicRange     string          `json:"dynamicRange"`
	DynamicRangeType string          `json:"dynamicRangeType"`
	Width            int             `json:"width"`
	Height           int             `json:"height"`
	DurationSeconds  int             `json:"durationSeconds"`
	ScanType         string          `json:"scanType"`
	Audio            []AudioTrack    `json:"audio"`
	Subtitles        []SubtitleTrack `json:"subtitles"`
}

type AudioTrack struct {
	Language string  `json:"language"` // ISO 639-2 as given by Radarr, "" = unknown
	Codec    string  `json:"codec"`
	Bitrate  int64   `json:"bitrate"`
	Channels float64 `json:"channels"`
	Title    string  `json:"title"`
}

type SubtitleTrack struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Forced   bool   `json:"forced"`
}

type HistoryEvent struct {
	ID          int
	MovieID     int
	EventType   string
	Date        time.Time
	SourceTitle string
	DownloadID  string
	Quality     Quality
	Languages   []string
	Data        map[string]string // lower-case keys, free of secrets
}

// Exception is a file accepted as it is by the user.
type Exception struct {
	MovieID     int
	MovieFileID int
	Rule        string // "" = every rule
}

// ActionKind tells how a download was requested.
type ActionKind string

const (
	ActionGrab       ActionKind = "grab"        // release chosen by the user
	ActionAutoSearch ActionKind = "auto_search" // Radarr picks the release, or none
)

type ActionState string

const (
	// Active states.
	StateSending       ActionState = "SENDING"        // request to Radarr in progress
	StateSearching     ActionState = "SEARCHING"      // automatic search running
	StateWaiting       ActionState = "WAITING"        // accepted, not in the queue yet
	StateDownloading   ActionState = "DOWNLOADING"    //
	StateImporting     ActionState = "IMPORTING"      // downloaded, import or analysis pending
	StateImportBlocked ActionState = "IMPORT_BLOCKED" // needs the user, in Radarr
	StateFailedPending ActionState = "FAILED_PENDING" // Radarr is about to give up
	// Final states.
	StateImported ActionState = "IMPORTED" // the only success
	StateFailed   ActionState = "FAILED"
	StateIgnored  ActionState = "IGNORED" // removed from the queue without import
	StateNothing  ActionState = "NOTHING" // automatic search without any download
	StateLost     ActionState = "LOST"    // Radarr no longer mentions it
)

var finalStates = []ActionState{StateImported, StateFailed, StateIgnored, StateNothing, StateLost}

// Final reports whether the action is over.
func (s ActionState) Final() bool { return slices.Contains(finalStates, s) }

// Action is the journal entry of a download requested by the user.
type Action struct {
	ID         int64
	MovieID    int
	MovieTitle string
	Kind       ActionKind
	State      ActionState
	Message    string // details from Radarr
	CreatedAt  time.Time
	UpdatedAt  time.Time

	// Release: known at once for a grab, later (or never) for a search.
	Release   string
	Quality   string
	SizeBytes int64
	Indexer   string

	DownloadID string
	CommandID  int     // automatic search only
	Progress   float64 // 0 to 1
	// LastHistoryID is the newest event of the movie before the action: only
	// later events can concern it.
	LastHistoryID int

	Before *FileSummary // nil = the movie had no file
	After  *FileSummary // set once imported
}

// FileSummary is what is compared before and after a download.
type FileSummary struct {
	Quality   string   `json:"quality"`
	Codec     string   `json:"codec"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	SizeBytes int64    `json:"sizeBytes"`
	Score     *int     `json:"score"`
	Verdict   string   `json:"verdict"`
	Problems  []string `json:"problems"`
}

type ScanStatus string

const (
	ScanRunning   ScanStatus = "running"
	ScanSucceeded ScanStatus = "succeeded"
	ScanFailed    ScanStatus = "failed"
)

type Scan struct {
	ID            int64
	Status        ScanStatus
	StartedAt     time.Time
	FinishedAt    *time.Time
	Error         string
	RadarrVersion string
	HistoryMode   HistoryMode
	Movies        int
	MovieFiles    int
	HistoryEvents int
}
