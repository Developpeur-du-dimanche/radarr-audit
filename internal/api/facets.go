package api

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/scan"
)

const (
	unknownValue = "inconnu" // the information is missing
	sdr          = "SDR"
)

// facets gives, for each filter of the library, the values a movie matches. The
// key is the query parameter. The dashboard counts and the list both use it, so
// they always agree. Movies without a file match no file filter.
var facets = map[string]func(scan.Report) []string{
	"profile":    func(r scan.Report) []string { return []string{r.ProfileName} },
	"genre":      func(r scan.Report) []string { return r.Movie.Genres },
	"monitored":  func(r scan.Report) []string { return []string{strconv.FormatBool(r.Movie.Monitored)} },
	"language":   func(r scan.Report) []string { return []string{cmp.Or(r.Movie.OriginalLanguage, unknownValue)} },
	"rootFolder": func(r scan.Report) []string { return []string{cmp.Or(r.Movie.RootFolder, unknownValue)} },
	"tag": func(r scan.Report) []string {
		if len(r.Tags) == 0 {
			return []string{""} // selectable as "no tag"
		}
		return r.Tags
	},
	"outcome": func(r scan.Report) []string { // of the last redownload
		if n := len(r.History.Redownloads); n > 0 {
			return []string{string(r.History.Redownloads[n-1].Outcome)}
		}
		return nil
	},
	"quality":    fileFacet(func(r scan.Report) string { return r.File.Quality.Name }),
	"codec":      fileFacet(codecOf),
	"resolution": fileFacet(resolutionOf),
	"hdr":        fileFacet(dynamicRangeOf),
	"group":      fileFacet(func(r scan.Report) string { return cmp.Or(r.File.ReleaseGroup, unknownValue) }),
	"audio":      audioLanguages,
	"accepted": fileFacet(func(r scan.Report) string {
		return strconv.FormatBool(r.Accepted.All || len(r.Accepted.Rules) > 0)
	}),
}

// filters adds to the facets the three filters the dashboard counts apart.
var filters = func() map[string]func(scan.Report) []string {
	all := maps.Clone(facets)
	all["verdict"] = func(r scan.Report) []string { return []string{string(r.Audit.Verdict)} }
	all["history"] = fileFacet(func(r scan.Report) string { return string(r.History.Status) })
	all["rule"] = func(r scan.Report) []string {
		var out []string
		for _, f := range r.Audit.Findings {
			if f.Problem() {
				out = append(out, string(f.Rule))
			}
		}
		return out
	}
	return all
}()

func fileFacet(value func(scan.Report) string) func(scan.Report) []string {
	return func(r scan.Report) []string {
		if r.File == nil {
			return nil
		}
		return []string{value(r)}
	}
}

func codecOf(r scan.Report) string {
	if r.File.MediaInfo == nil {
		return unknownValue
	}
	return cmp.Or(audit.CodecName(r.File.MediaInfo.VideoCodec), unknownValue)
}

func resolutionOf(r scan.Report) string {
	if r.File.MediaInfo == nil {
		return unknownValue
	}
	return cmp.Or(audit.ResolutionName(r.File.MediaInfo.Width, r.File.MediaInfo.Height), unknownValue)
}

// dynamicRangeOf relies on Radarr leaving both fields empty for SDR.
func dynamicRangeOf(r scan.Report) string {
	if r.File.MediaInfo == nil {
		return unknownValue
	}
	return cmp.Or(r.File.MediaInfo.DynamicRangeType, r.File.MediaInfo.DynamicRange, sdr)
}

// bibliographic maps the ISO 639-2/B codes to their 639-2/T equivalent, since
// files use both ("fre" and "fra").
var bibliographic = map[string]string{
	"alb": "sqi", "arm": "hye", "baq": "eus", "bur": "mya", "chi": "zho", "cze": "ces", "dut": "nld", "fre": "fra",
	"geo": "kat", "ger": "deu", "gre": "ell", "ice": "isl", "mac": "mkd", "mao": "mri", "may": "msa", "per": "fas",
	"rum": "ron", "slo": "slk", "tib": "bod", "wel": "cym",
}

func audioLanguages(r scan.Report) []string {
	if r.File == nil {
		return nil
	}
	if r.File.MediaInfo == nil || len(r.File.MediaInfo.Audio) == 0 {
		return []string{unknownValue}
	}
	var out []string
	for _, track := range r.File.MediaInfo.Audio {
		lang := strings.ToLower(strings.TrimSpace(track.Language))
		lang = cmp.Or(bibliographic[lang], lang)
		if lang == "" || lang == "und" {
			lang = unknownValue
		}
		if !slices.Contains(out, lang) { // one count per movie
			out = append(out, lang)
		}
	}
	return out
}

// bounds is an inclusive range, either end being optional.
type bounds struct{ min, max *float64 }

// parseBounds reads <name>Min and <name>Max. Sizes are in gigabytes.
func parseBounds(q url.Values, name string) (b bounds, err error) {
	read := func(param string) *float64 {
		raw := q.Get(param)
		if raw == "" || err != nil {
			return nil
		}
		n, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			err = fmt.Errorf("%s doit être un nombre", param)
			return nil
		}
		return &n
	}
	b.min, b.max = read(name+"Min"), read(name+"Max")
	return b, err
}

// contains accepts everything without limits. Otherwise an unknown value never
// matches.
func (b bounds) contains(value float64, known bool) bool {
	if b.min == nil && b.max == nil {
		return true
	}
	return known && (b.min == nil || value >= *b.min) && (b.max == nil || value <= *b.max)
}
