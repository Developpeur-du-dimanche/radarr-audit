// Package audit holds the audit rules and the verdict. Everything here is pure:
// no I/O and no dependency on Radarr, the database or the API.
package audit

import "slices"

// Verdict is the overall conclusion for one movie.
type Verdict string

const (
	Redownload Verdict = "REDOWNLOAD"
	Candidate  Verdict = "CANDIDATE"
	OK         Verdict = "OK"
	Unknown    Verdict = "UNKNOWN"
	Missing    Verdict = "MISSING"
)

// Verdicts lists every verdict, most urgent first.
var Verdicts = []Verdict{Redownload, Candidate, Unknown, OK, Missing}

type Severity string

const (
	Critical Severity = "critical"
	Warning  Severity = "warning"
	Info     Severity = "info"
	Off      Severity = "off" // the rule is not run
)

// Status is the outcome of one rule.
type Status string

const (
	Triggered    Status = "triggered"
	Passed       Status = "passed"
	NotEvaluable Status = "not_evaluable"
)

// Finding explains the outcome of a rule. The texts are in French, ready to be
// displayed.
type Finding struct {
	Rule     RuleID
	Severity Severity
	Status   Status
	Observed string // value found
	Expected string // value required
	Note     string // reason or caveat, may be empty
	Accepted bool   // the user accepts it: no effect on the verdict
}

// Result is the audit of one movie.
type Result struct {
	Verdict  Verdict
	Findings []Finding // one per enabled rule, in catalogue order
}

type Movie struct {
	Title          string
	OriginalTitle  string
	Year           int
	FrenchOriginal bool // the original language is French
	RuntimeMinutes int  // 0 = unknown
	Tags           []int
}

type File struct {
	Names             []string // release name first when known, then file name
	SizeBytes         int64
	Quality           Quality
	CustomFormatScore *int // nil = unknown
	CutoffNotMet      bool
	Media             *Media // nil = never analysed
	Accepted          Accepted
}

// Accepted is what the user decided to ignore for this very file.
type Accepted struct {
	All   bool
	Rules []RuleID
}

func (a Accepted) covers(id RuleID) bool { return a.All || slices.Contains(a.Rules, id) }

// Problem reports whether the finding is a defect the user has not accepted.
func (f Finding) Problem() bool { return f.Status == Triggered && !f.Accepted }

type Quality struct {
	ID         int // 0 = unknown quality
	Name       string
	Source     string
	Resolution int // 0 = not stated
	Modifier   string
}

// Media uses 0 and "" for unknown values.
type Media struct {
	VideoCodec      string
	VideoBitrate    int64 // bits per second
	Width, Height   int
	DurationSeconds int
	Audio           []AudioTrack
}

type AudioTrack struct {
	Language string
	Title    string
	Bitrate  int64
}

type Profile struct {
	Name              string
	AllowedQualities  map[int]bool // every quality of the profile, by id
	CutoffName        string       // effective quality cutoff
	MinFormatScore    int
	CutoffFormatScore int
}
