package audit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Comparison tells what a release would change, judging by what it announces.
// Nothing is certain before the import.
type Comparison struct {
	Fixes      []Finding // current defects the release should not have
	Introduces []Finding // critical or warning defects the current file lacks
	Unsure     []Finding // current defects the release says nothing about
	Notes      []string
}

// ReleaseInfo is what a search result says about a release.
type ReleaseInfo struct {
	Title        string
	SizeBytes    int64
	Quality      Quality
	Score        int
	CutoffNotMet bool
	Languages    []string // as named by Radarr
}

// A duration or a real resolution cannot be read from a search result.
var notAnnounced = []RuleID{Truncated, ResolutionMismatch}

// Compare audits the release as if it were the file, then lists the differences
// with the current result. A nil file means the movie has none.
func Compare(m Movie, current *File, r ReleaseInfo, p *Profile, s Settings) Comparison {
	candidate := r.asFile(m)
	before := map[RuleID]Finding{}
	for _, f := range Evaluate(m, current, p, s).Findings {
		before[f.Rule] = f
	}
	tooHeavy := current != nil && current.SizeBytes > 0 && candidate.codecFamily() == HEVC &&
		float64(r.SizeBytes) > float64(current.SizeBytes)*s.MaxHEVCSizeRatio

	var out Comparison
	for _, after := range Evaluate(m, &candidate, p, s).Findings {
		old := before[after.Rule]
		wasTriggered := old.Status == Triggered
		switch {
		case after.Rule == CFBelowCutoff:
			// Too common to be worth mentioning.
		case wasTriggered && old.Accepted:
			// The user does not want it fixed.
		case slices.Contains(notAnnounced, after.Rule):
			if wasTriggered {
				out.Unsure = append(out.Unsure, old)
			}
		case after.Rule == PlainH264 && wasTriggered && after.Status == Passed && tooHeavy:
			out.Notes = append(out.Notes, fmt.Sprintf("HEVC, mais plus de %s fois plus lourd que le fichier actuel",
				strings.Replace(fmt.Sprintf("%.3g", s.MaxHEVCSizeRatio), ".", ",", 1)))
		case wasTriggered && after.Status == Passed:
			out.Fixes = append(out.Fixes, old)
		case wasTriggered && after.Status == NotEvaluable:
			out.Unsure = append(out.Unsure, old)
		case !wasTriggered && after.Status == Triggered && after.Severity != Info:
			out.Introduces = append(out.Introduces, after)
		}
	}
	return out
}

// Recommended reports whether the release fixes a real defect without adding a
// critical one, nor an excessive size.
func (c Comparison) Recommended() bool {
	return slices.ContainsFunc(c.Fixes, func(f Finding) bool { return f.Severity != Info }) &&
		!slices.ContainsFunc(c.Introduces, func(f Finding) bool { return f.Severity == Critical || f.Rule == Oversized })
}

func (f File) codecFamily() CodecFamily {
	family, _ := familyOf(f.Media.VideoCodec)
	return family
}

func (r ReleaseInfo) asFile(m Movie) File {
	media := &Media{VideoCodec: codecInTitle(r.Title), DurationSeconds: m.RuntimeMinutes * 60, Audio: r.audio(m)}
	for _, n := range nominal {
		if n.lines == r.Quality.Resolution {
			media.Width, media.Height = n.width, n.height
		}
	}
	if media.Width == 0 && r.Quality.ID != 0 {
		media.Width, media.Height = 720, 480 // DVD, SDTV, CAM...
	}
	return File{Names: []string{r.Title}, SizeBytes: r.SizeBytes, Quality: r.Quality, CustomFormatScore: &r.Score,
		CutoffNotMet: r.CutoffNotMet, Media: media}
}

var titleCodecs = []struct {
	pattern *regexp.Regexp
	codec   string
}{
	{regexp.MustCompile(`(?i)\b(?:x265|h[. ]?265|hevc)\b`), "x265"},
	{regexp.MustCompile(`(?i)\b(?:x264|h[. ]?264|avc)\b`), "x264"},
	{regexp.MustCompile(`(?i)\bav1\b`), "av1"},
	{regexp.MustCompile(`(?i)\bxvid\b`), "xvid"},
	{regexp.MustCompile(`(?i)\bdivx\b`), "divx"},
	{regexp.MustCompile(`(?i)\bvc-?1\b`), "vc1"},
	{regexp.MustCompile(`(?i)\bmpeg-?2\b`), "mpeg2"},
}

func codecInTitle(title string) string {
	for _, c := range titleCodecs {
		if c.pattern.MatchString(title) {
			return c.codec
		}
	}
	return ""
}

var (
	// VOSTFR and SUBFRENCH only announce subtitles: \b keeps them out.
	frenchInTitle = regexp.MustCompile(`(?i)\b(?:true)?french\b|\bvf(?:f|q|i|2)?\b|\bvof\b`)
	multiInTitle  = regexp.MustCompile(`(?i)\bmulti\b`)
)

// audio guesses the tracks. "MULTi" does not say which languages are included,
// so it gives an unknown one, and the rule stays not evaluable.
func (r ReleaseInfo) audio(m Movie) []AudioTrack {
	tail := withoutTitle(r.Title, m)
	if slices.Contains(r.Languages, "French") || frenchInTitle.MatchString(tail) {
		return []AudioTrack{{Language: "fre"}}
	}
	if multiInTitle.MatchString(tail) || len(r.Languages) == 0 {
		return []AudioTrack{{}}
	}
	var out []AudioTrack
	for _, lang := range r.Languages {
		switch lang {
		case "Unknown", "Any", "Original":
			lang = ""
		}
		out = append(out, AudioTrack{Language: lang})
	}
	return out
}
