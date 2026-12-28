package audit

// Settings are the user-adjustable parameters of the rules.
type Settings struct {
	Severities map[RuleID]Severity `json:"severities"`

	// MinDurationRatio is the shortest acceptable file duration, relative to the
	// official runtime. 0.85 leaves room for PAL speed-up (4 %) and other cuts.
	MinDurationRatio float64 `json:"minDurationRatio"`

	// OriginalVersionTags are the Radarr tags of movies wanted without French.
	OriginalVersionTags []int `json:"originalVersionTags"`

	PreferHEVC bool `json:"preferHevc"`

	// MaxHEVCSizeRatio is how much heavier than the current file a HEVC release
	// may be and still count as an improvement over H.264.
	MaxHEVCSizeRatio float64 `json:"maxHevcSizeRatio"`

	// Bitrates holds the acceptable video bitrate per codec and resolution.
	Bitrates map[CodecFamily]map[Resolution]BitrateRange `json:"bitrates"`
}

// BitrateRange is in kilobits per second.
type BitrateRange struct {
	Min int64 `json:"min"`
	Max int64 `json:"max"`
}

type Resolution string

const (
	SD    Resolution = "SD"
	HD720 Resolution = "720p"
	HD    Resolution = "1080p"
	UHD   Resolution = "2160p"
)

// DefaultSettings returns a fresh copy of the defaults.
//
// The bitrate thresholds are HEURISTICS, not standards: the bitrate a movie
// needs depends on its grain, motion and encoder. Min is where a typical movie
// starts to show visible defects, so ordinary streaming releases stay above it.
// Max is far beyond a careful encode: a 1080p H.264 remux exceeds it.
func DefaultSettings() Settings {
	severities := make(map[RuleID]Severity, len(Rules))
	for _, r := range Rules {
		severities[r.ID] = r.DefaultSeverity
	}
	return Settings{
		Severities:          severities,
		OriginalVersionTags: []int{},
		MinDurationRatio:    0.85,
		PreferHEVC:          true,
		MaxHEVCSizeRatio:    1.5,
		Bitrates: map[CodecFamily]map[Resolution]BitrateRange{
			// Reference codec.
			H264: {SD: {700, 5_000}, HD720: {1_500, 10_000}, HD: {3_000, 20_000}, UHD: {12_000, 60_000}},
			// About 40 % lighter than H.264 at equal quality. Also used for VP9.
			HEVC: {SD: {400, 3_500}, HD720: {900, 7_000}, HD: {1_800, 15_000}, UHD: {7_000, 50_000}},
			// About 50 % lighter than H.264. Also used for VVC.
			AV1: {SD: {350, 3_000}, HD720: {750, 6_000}, HD: {1_500, 12_000}, UHD: {5_500, 40_000}},
			// MPEG-2, XviD, DivX, VC-1... need more than H.264. A 700 MB XviD
			// rip is near 900 kb/s, a DVD near 6 000 kb/s.
			Legacy: {SD: {800, 10_000}, HD720: {3_000, 18_000}, HD: {6_000, 35_000}, UHD: {20_000, 80_000}},
		},
	}
}
