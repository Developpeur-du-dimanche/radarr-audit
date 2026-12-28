package api

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/history"
	"radarr-audit/internal/scan"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
	unknownCodec    = "inconnu" // filter value for a file without a known codec
)

// analysis answers the request itself and returns nil on error.
func (s *server) analysis(w http.ResponseWriter, r *http.Request) *scan.Analysis {
	a, err := s.Analyzer.Current(r.Context())
	if err != nil {
		s.internalError(w, err)
		return nil
	}
	return a
}

type countDTO struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type ruleCountDTO struct {
	Rule     audit.RuleID   `json:"rule"`
	Label    string         `json:"label"`
	Severity audit.Severity `json:"severity"`
	Count    int            `json:"count"`
}

type summaryDTO struct {
	LastScan  *scanDTO       `json:"lastScan"` // null = never scanned
	Movies    int            `json:"movies"`
	SizeBytes int64          `json:"sizeBytes"`
	Verdicts  []countDTO     `json:"verdicts"` // every verdict, even at 0
	History   []countDTO     `json:"history"`  // movies with a file only
	Rules     []ruleCountDTO `json:"rules"`    // triggered rules, most frequent first
	// Values available for the library filters.
	Profiles  []countDTO `json:"profiles"`
	Qualities []countDTO `json:"qualities"`
	Codecs    []countDTO `json:"codecs"`
}

func (s *server) getSummary(w http.ResponseWriter, r *http.Request) {
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	out := summaryDTO{LastScan: toScanDTO(a.Scan), Movies: len(a.Reports), Rules: []ruleCountDTO{}}
	verdicts, statuses := map[string]int{}, map[string]int{}
	profiles, qualities, codecs := map[string]int{}, map[string]int{}, map[string]int{}
	rules := map[audit.RuleID]int{}
	for _, rep := range a.Reports {
		verdicts[string(rep.Audit.Verdict)]++
		profiles[rep.ProfileName]++
		if rep.File == nil {
			continue
		}
		out.SizeBytes += rep.File.SizeBytes
		statuses[string(rep.History.Status)]++
		qualities[rep.File.Quality.Name]++
		codecs[codecOf(rep)]++
		for _, f := range rep.Audit.Findings {
			if f.Status == audit.Triggered {
				rules[f.Rule]++
			}
		}
	}
	for _, v := range audit.Verdicts {
		out.Verdicts = append(out.Verdicts, countDTO{string(v), verdicts[string(v)]})
	}
	for _, st := range history.Statuses {
		out.History = append(out.History, countDTO{string(st), statuses[string(st)]})
	}
	for _, rule := range audit.Rules {
		if n := rules[rule.ID]; n > 0 {
			out.Rules = append(out.Rules, ruleCountDTO{rule.ID, rule.Label, s.severity(rule), n})
		}
	}
	slices.SortStableFunc(out.Rules, func(a, b ruleCountDTO) int { return b.Count - a.Count })
	out.Profiles, out.Qualities, out.Codecs = sortedCounts(profiles), sortedCounts(qualities), sortedCounts(codecs)
	s.writeJSON(w, http.StatusOK, out)
}

func (s *server) severity(rule audit.Rule) audit.Severity {
	if sev := s.Analyzer.Settings().Severities[rule.ID]; sev != "" {
		return sev
	}
	return rule.DefaultSeverity
}

func sortedCounts(counts map[string]int) []countDTO {
	out := make([]countDTO, 0, len(counts))
	for value, n := range counts {
		out = append(out, countDTO{value, n})
	}
	slices.SortFunc(out, func(a, b countDTO) int { return cmp.Compare(a.Value, b.Value) })
	return out
}

type ruleDTO struct {
	ID              audit.RuleID   `json:"id"`
	Label           string         `json:"label"`
	Severity        audit.Severity `json:"severity"`
	DefaultSeverity audit.Severity `json:"defaultSeverity"`
}

func (s *server) getRules(w http.ResponseWriter, _ *http.Request) {
	out := make([]ruleDTO, len(audit.Rules))
	for i, rule := range audit.Rules {
		out[i] = ruleDTO{rule.ID, rule.Label, s.severity(rule), rule.DefaultSeverity}
	}
	s.writeJSON(w, http.StatusOK, out)
}

func codecOf(rep scan.Report) string {
	if rep.File.MediaInfo == nil || rep.File.MediaInfo.VideoCodec == "" {
		return unknownCodec
	}
	return audit.CodecName(rep.File.MediaInfo.VideoCodec)
}

type findingDTO struct {
	Rule     audit.RuleID   `json:"rule"`
	Label    string         `json:"label"`
	Severity audit.Severity `json:"severity"`
	Status   audit.Status   `json:"status"`
	Observed string         `json:"observed,omitempty"`
	Expected string         `json:"expected,omitempty"`
	Note     string         `json:"note,omitempty"`
}

func toFindingDTO(f audit.Finding) findingDTO {
	label := ""
	for _, rule := range audit.Rules {
		if rule.ID == f.Rule {
			label = rule.Label
		}
	}
	return findingDTO{f.Rule, label, f.Severity, f.Status, f.Observed, f.Expected, f.Note}
}

type movieDTO struct {
	ID               int            `json:"id"`
	Title            string         `json:"title"`
	Year             int            `json:"year"`
	Profile          string         `json:"profile"`
	Verdict          audit.Verdict  `json:"verdict"`
	Findings         []findingDTO   `json:"findings"` // triggered ones only
	History          history.Status `json:"history"`
	Redownloads      int            `json:"redownloads"`
	LastRedownloadAt *time.Time     `json:"lastRedownloadAt"`
	File             *movieFileDTO  `json:"file"` // null = no file
}

type movieFileDTO struct {
	Quality           string    `json:"quality"`
	Codec             string    `json:"codec"`
	Width             int       `json:"width"`
	Height            int       `json:"height"`
	SizeBytes         int64     `json:"sizeBytes"`
	CustomFormatScore *int      `json:"customFormatScore"`
	AddedAt           time.Time `json:"addedAt"`
}

func toMovieDTO(rep scan.Report) movieDTO {
	out := movieDTO{ID: rep.Movie.ID, Title: rep.Movie.Title, Year: rep.Movie.Year, Profile: rep.ProfileName,
		Verdict: rep.Audit.Verdict, Findings: []findingDTO{}, History: rep.History.Status,
		Redownloads: len(rep.History.Redownloads)}
	if n := len(rep.History.Redownloads); n > 0 {
		out.LastRedownloadAt = &rep.History.Redownloads[n-1].New.Date
	}
	for _, f := range rep.Audit.Findings {
		if f.Status == audit.Triggered {
			out.Findings = append(out.Findings, toFindingDTO(f))
		}
	}
	if f := rep.File; f != nil {
		out.File = &movieFileDTO{Quality: f.Quality.Name, Codec: codecOf(rep), SizeBytes: f.SizeBytes,
			CustomFormatScore: f.CustomFormatScore, AddedAt: f.AddedAt}
		if f.MediaInfo != nil {
			out.File.Width, out.File.Height = f.MediaInfo.Width, f.MediaInfo.Height
		}
	}
	return out
}

type movieListDTO struct {
	Total    int        `json:"total"` // after filtering
	Page     int        `json:"page"`
	PageSize int        `json:"pageSize"`
	Items    []movieDTO `json:"items"`
}

// listQuery is the decoded query string of GET /api/movies. A repeated filter
// means "any of", different filters are combined.
type listQuery struct {
	verdicts, statuses, rules, profiles, qualities, codecs []string

	search         string
	compare        func(a, b scan.Report) int
	descending     bool
	page, pageSize int
}

var sorts = map[string]func(a, b scan.Report) int{
	"title": func(a, b scan.Report) int { return cmp.Compare(fold(a.Movie.SortTitle), fold(b.Movie.SortTitle)) },
	"year":  func(a, b scan.Report) int { return a.Movie.Year - b.Movie.Year },
	"added": func(a, b scan.Report) int { return a.Movie.AddedAt.Compare(b.Movie.AddedAt) },
	"size":  func(a, b scan.Report) int { return cmp.Compare(sizeOf(a), sizeOf(b)) },
	"verdict": func(a, b scan.Report) int { // most urgent first
		return slices.Index(audit.Verdicts, a.Audit.Verdict) - slices.Index(audit.Verdicts, b.Audit.Verdict)
	},
	"redownloaded": func(a, b scan.Report) int { return lastRedownload(a).Compare(lastRedownload(b)) },
}

func sizeOf(r scan.Report) int64 {
	if r.File == nil {
		return 0
	}
	return r.File.SizeBytes
}

func lastRedownload(r scan.Report) time.Time {
	if n := len(r.History.Redownloads); n > 0 {
		return r.History.Redownloads[n-1].New.Date
	}
	return time.Time{}
}

func parseListQuery(q url.Values) (listQuery, error) {
	out := listQuery{verdicts: q["verdict"], statuses: q["history"], rules: q["rule"], profiles: q["profile"],
		qualities: q["quality"], codecs: q["codec"], search: fold(strings.TrimSpace(q.Get("q")))}
	for _, v := range out.verdicts {
		if !slices.Contains(audit.Verdicts, audit.Verdict(v)) {
			return out, fmt.Errorf("verdict inconnu : %q", v)
		}
	}
	for _, v := range out.statuses {
		if !slices.Contains(history.Statuses, history.Status(v)) {
			return out, fmt.Errorf("historique inconnu : %q", v)
		}
	}
	for _, v := range out.rules {
		if !slices.ContainsFunc(audit.Rules, func(r audit.Rule) bool { return string(r.ID) == v }) {
			return out, fmt.Errorf("règle inconnue : %q", v)
		}
	}
	var ok bool
	if out.compare, ok = sorts[cmp.Or(q.Get("sort"), "title")]; !ok {
		return out, fmt.Errorf("tri inconnu : %q", q.Get("sort"))
	}
	switch order := q.Get("order"); order {
	case "", "asc":
	case "desc":
		out.descending = true
	default:
		return out, fmt.Errorf("ordre inconnu : %q", order)
	}
	var err error
	if out.page, err = positive(q, "page", 1, 1_000_000); err != nil {
		return out, err
	}
	out.pageSize, err = positive(q, "pageSize", defaultPageSize, maxPageSize)
	return out, err
}

func positive(q url.Values, name string, def, limit int) (int, error) {
	raw := q.Get(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > limit {
		return 0, fmt.Errorf("%s doit être compris entre 1 et %d", name, limit)
	}
	return n, nil
}

func (q listQuery) matches(rep scan.Report) bool {
	accepts := func(wanted []string, value string) bool { return len(wanted) == 0 || slices.Contains(wanted, value) }
	if !accepts(q.verdicts, string(rep.Audit.Verdict)) || !accepts(q.profiles, rep.ProfileName) {
		return false
	}
	if q.search != "" && !strings.Contains(fold(rep.Movie.Title), q.search) &&
		!strings.Contains(fold(rep.Movie.OriginalTitle), q.search) {
		return false
	}
	if rep.File == nil {
		// These filters describe a file.
		return len(q.statuses)+len(q.rules)+len(q.qualities)+len(q.codecs) == 0
	}
	return accepts(q.statuses, string(rep.History.Status)) && accepts(q.qualities, rep.File.Quality.Name) &&
		accepts(q.codecs, codecOf(rep)) &&
		(len(q.rules) == 0 || slices.ContainsFunc(rep.Audit.Findings, func(f audit.Finding) bool {
			return f.Status == audit.Triggered && slices.Contains(q.rules, string(f.Rule))
		}))
}

var accents = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e",
	"ë", "e", "î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u",
	"ñ", "n", "ÿ", "y", "œ", "oe", "æ", "ae", "’", "'")

// fold makes the search and the sort ignore case and accents.
func fold(s string) string { return accents.Replace(strings.ToLower(s)) }

func (s *server) listMovies(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r.URL.Query())
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a := s.analysis(w, r)
	if a == nil {
		return
	}
	var found []scan.Report
	for _, rep := range a.Reports {
		if query.matches(rep) {
			found = append(found, rep)
		}
	}
	slices.SortFunc(found, func(a, b scan.Report) int {
		order := query.compare(a, b)
		if query.descending {
			order = -order
		}
		// Ties need a fixed order, or pages could overlap.
		return cmp.Or(order, sorts["title"](a, b), a.Movie.ID-b.Movie.ID)
	})
	out := movieListDTO{Total: len(found), Page: query.page, PageSize: query.pageSize, Items: []movieDTO{}}
	start := min((query.page-1)*query.pageSize, len(found))
	for _, rep := range found[start:min(start+query.pageSize, len(found))] {
		out.Items = append(out.Items, toMovieDTO(rep))
	}
	s.writeJSON(w, http.StatusOK, out)
}
