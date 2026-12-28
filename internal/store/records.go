package store

import "time"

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
