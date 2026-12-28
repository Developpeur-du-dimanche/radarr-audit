package audit

import (
	"testing"
)

func TestAcceptedFindings(t *testing.T) {
	tests := map[string]struct {
		accepted Accepted
		noMedia  bool
		want     Verdict
		problems int
	}{
		"nothing accepted":      {Accepted{}, false, Redownload, 2},
		"the critical one":      {Accepted{Rules: []RuleID{MissingFrench}}, false, Candidate, 1},
		"both":                  {Accepted{Rules: []RuleID{MissingFrench, LegacyCodec}}, false, OK, 0},
		"another rule":          {Accepted{Rules: []RuleID{Is3D}}, false, Redownload, 2},
		"the whole file":        {Accepted{All: true}, false, OK, 0},
		"a file never analysed": {Accepted{All: true}, true, OK, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, f, p, s := good()
			f.Media.Audio = []AudioTrack{{Language: "eng"}}
			f.Media.VideoCodec, f.Media.VideoBitrate = "mpeg2", 10_000_000
			if tt.noMedia {
				f.Media = nil
			}
			f.Accepted = tt.accepted
			res := Evaluate(m, &f, p, s)
			problems := 0
			for _, finding := range res.Findings {
				if finding.Problem() {
					problems++
				}
			}
			if res.Verdict != tt.want || problems != tt.problems {
				t.Errorf("verdict = %s, problems = %d, want %s and %d", res.Verdict, problems, tt.want, tt.problems)
			}
		})
	}

	m, f, p, s := good()
	f.Media.Audio = []AudioTrack{{Language: "eng"}}
	f.Accepted.Rules = []RuleID{MissingFrench}
	r := ReleaseInfo{Title: "X.2011.VFF.1080p.BluRay.x265", SizeBytes: 5e9, Quality: f.Quality, Score: 50, Languages: []string{"French"}}
	if got := Compare(m, &f, r, p, s); len(got.Fixes) != 0 || got.Recommended() {
		t.Errorf("a release is recommended for an accepted defect: %+v", got)
	}
}

func TestValidateSettings(t *testing.T) {
	if err := DefaultSettings().Validate(); err != nil {
		t.Fatalf("defaults: %v", err)
	}
	for name, edit := range map[string]func(*Settings){
		"unknown rule":     func(s *Settings) { s.Severities["nope"] = Critical },
		"unknown severity": func(s *Settings) { s.Severities[Is3D] = "nope" },
		"missing severity": func(s *Settings) { delete(s.Severities, Is3D) },
		"duration":         func(s *Settings) { s.MinDurationRatio = 1.2 },
		"HEVC ratio":       func(s *Settings) { s.MaxHEVCSizeRatio = 0.5 },
		"missing codec":    func(s *Settings) { delete(s.Bitrates, HEVC) },
		"missing size":     func(s *Settings) { delete(s.Bitrates[HEVC], UHD) },
		"min above max":    func(s *Settings) { s.Bitrates[HEVC][UHD] = BitrateRange{10, 5} },
		"negative bitrate": func(s *Settings) { s.Bitrates[HEVC][UHD] = BitrateRange{-1, 5} },
	} {
		s := DefaultSettings()
		edit(&s)
		if s.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
