// Package history rebuilds the successive downloads of a movie from Radarr
// events. Everything here is pure: no I/O and no dependency on Radarr, the
// database or the API.
package history

import (
	"slices"
	"strings"
	"time"
)

// Event types, as named by Radarr.
const (
	Grabbed         = "grabbed"
	Imported        = "downloadFolderImported"
	DownloadFailed  = "downloadFailed"
	DownloadIgnored = "downloadIgnored"
	FileDeleted     = "movieFileDeleted"
)

// ReasonUpgrade is the deletion reason of a file replaced by a better one.
const ReasonUpgrade = "Upgrade"

type Event struct {
	ID         int
	Type       string
	Date       time.Time
	Release    string // release name, or path for a deletion
	DownloadID string
	FileID     string
	Quality    Quality
	SizeBytes  *int64
	Score      *int   // custom format score at the time of the event
	Reason     string // deletions
	Message    string // failures
	Indexer    string
}

type Quality struct {
	ID         int // 0 = unknown
	Name       string
	Resolution int
	Revision   int // proper and repack level
}

type Status string

const (
	Never        Status = "NEVER"
	Redownloaded Status = "REDOWNLOADED"
	Unknown      Status = "UNKNOWN"
)

// Statuses lists every status.
var Statuses = []Status{Redownloaded, Never, Unknown}

// Outcome compares a redownload with the file it replaced.
type Outcome string

const (
	Improved       Outcome = "IMPROVED"
	Equivalent     Outcome = "EQUIVALENT"
	Degraded       Outcome = "DEGRADED"
	OutcomeUnknown Outcome = "UNKNOWN" // not enough data to compare
)

// Basis is what decided the outcome.
type Basis string

const (
	ByQuality  Basis = "quality"
	ByRevision Basis = "revision"
	ByScore    Basis = "custom_format_score"
	ByNothing  Basis = ""
)

type Import struct {
	Date      time.Time
	Release   string
	Quality   Quality
	SizeBytes *int64
	Score     *int
}

type Redownload struct {
	Old, New Import
	Outcome  Outcome
	Basis    Basis
	// DeletionReason is why Radarr removed the old file. Only ReasonUpgrade
	// makes the redownload an upgrade. Empty when Radarr recorded no deletion.
	DeletionReason string
}

type AttemptStatus string

const (
	AttemptFailed   AttemptStatus = "FAILED"
	AttemptIgnored  AttemptStatus = "IGNORED"
	AttemptNoImport AttemptStatus = "NO_IMPORT" // no known ending, maybe in progress
)

// Attempt is a grab that never led to an import.
type Attempt struct {
	Date      time.Time
	Release   string
	Quality   Quality
	SizeBytes *int64
	Score     *int
	Indexer   string
	Status    AttemptStatus
	Message   string
}

type Result struct {
	Status      Status
	Imports     []Import
	Redownloads []Redownload
	Attempts    []Attempt
	// ReplacedUnknown is true when the first known import replaced a file whose
	// origin is not in the history. It does not count as a redownload.
	ReplacedUnknown bool
}

// Rebuild analyses the events of one movie. ranks gives the position of each
// quality in the profile, higher being better.
//
// Only imports matter: a file whose size or codec changed without an import was
// re-encoded in place (Tdarr), not downloaded again.
func Rebuild(events []Event, hasFile bool, ranks map[int]int) Result {
	events = slices.Clone(events)
	slices.SortStableFunc(events, func(a, b Event) int {
		if c := a.Date.Compare(b.Date); c != 0 {
			return c
		}
		return a.ID - b.ID
	})

	imports := distinctImports(events)
	res := Result{Status: Never, Attempts: attempts(events)}
	switch {
	case len(imports) >= 2:
		res.Status = Redownloaded
	case len(imports) == 0 && hasFile:
		res.Status = Unknown
	}
	for i, at := range imports {
		current := toImport(events[at])
		res.Imports = append(res.Imports, current)
		if i == 0 {
			res.ReplacedUnknown = deletionReason(events, -1, at) == ReasonUpgrade
			continue
		}
		old := res.Imports[i-1]
		outcome, basis := compare(old, current, ranks)
		res.Redownloads = append(res.Redownloads, Redownload{Old: old, New: current, Outcome: outcome, Basis: basis,
			DeletionReason: deletionReason(events, imports[i-1], at)})
	}
	return res
}

// distinctImports returns the indexes of the imports, ignoring one that repeats
// the previous import. Going back to an earlier release (A, B, A) does count.
func distinctImports(events []Event) []int {
	var out []int
	for i, e := range events {
		if e.Type != Imported {
			continue
		}
		if len(out) > 0 && sameImport(events[out[len(out)-1]], e) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func sameImport(a, b Event) bool {
	if a.DownloadID != "" && b.DownloadID != "" {
		return strings.EqualFold(a.DownloadID, b.DownloadID)
	}
	return a.FileID != "" && a.FileID == b.FileID
}

// deletionReason returns the last deletion between two imports. Radarr deletes
// the old file just before it records the import.
func deletionReason(events []Event, previous, next int) string {
	for i := next - 1; i > previous; i-- {
		if events[i].Type == FileDeleted {
			return events[i].Reason
		}
	}
	return ""
}

func toImport(e Event) Import {
	return Import{Date: e.Date, Release: e.Release, Quality: e.Quality, SizeBytes: e.SizeBytes, Score: e.Score}
}

// compare follows the order Radarr uses: quality, revision, then score.
func compare(old, current Import, ranks map[int]int) (Outcome, Basis) {
	quality, known := compareQuality(old.Quality, current.Quality, ranks)
	if !known {
		return OutcomeUnknown, ByNothing
	}
	if quality != 0 {
		return outcome(quality), ByQuality
	}
	if old.Quality.ID == current.Quality.ID && old.Quality.Revision != current.Quality.Revision {
		return outcome(current.Quality.Revision - old.Quality.Revision), ByRevision
	}
	if old.Score != nil && current.Score != nil && *old.Score != *current.Score {
		return outcome(*current.Score - *old.Score), ByScore
	}
	return Equivalent, ByNothing
}

func compareQuality(old, current Quality, ranks map[int]int) (diff int, known bool) {
	if old.ID == 0 || current.ID == 0 {
		return 0, false
	}
	if old.ID == current.ID {
		return 0, true
	}
	oldRank, okOld := ranks[old.ID]
	currentRank, okCurrent := ranks[current.ID]
	if okOld && okCurrent {
		return currentRank - oldRank, true
	}
	if old.Resolution > 0 && current.Resolution > 0 && old.Resolution != current.Resolution {
		return current.Resolution - old.Resolution, true
	}
	return 0, false
}

func outcome(diff int) Outcome {
	if diff > 0 {
		return Improved
	}
	return Degraded
}

// attempts returns the grabs not followed by an import of the same download.
func attempts(events []Event) []Attempt {
	var out []Attempt
	for i, grab := range events {
		if grab.Type != Grabbed {
			continue
		}
		a := Attempt{Date: grab.Date, Release: grab.Release, Quality: grab.Quality, SizeBytes: grab.SizeBytes,
			Score: grab.Score, Indexer: grab.Indexer, Status: AttemptNoImport}
		if end := ending(events[i+1:], grab); end != nil {
			switch end.Type {
			case Imported:
				continue
			case DownloadFailed:
				a.Status = AttemptFailed
			case DownloadIgnored:
				a.Status = AttemptIgnored
			}
			a.Message = end.Message
		}
		out = append(out, a)
	}
	return out
}

// ending finds how a grab ended, stopping at the next grab of the same download.
func ending(later []Event, grab Event) *Event {
	for i, e := range later {
		same := strings.EqualFold(e.DownloadID, grab.DownloadID)
		if e.DownloadID == "" || grab.DownloadID == "" {
			same = strings.EqualFold(e.Release, grab.Release)
		}
		if !same {
			continue
		}
		switch e.Type {
		case Imported, DownloadFailed, DownloadIgnored:
			return &later[i]
		case Grabbed:
			return nil
		}
	}
	return nil
}
