package audit

import (
	"strings"
	"testing"
)

func ptr(n int) *int { return &n }

// good returns a movie on which no rule triggers.
func good() (Movie, File, *Profile, Settings) {
	return Movie{Title: "Le Phare", OriginalTitle: "The Lighthouse", Year: 2011, RuntimeMinutes: 100},
		File{
			Names:     []string{"Le.Phare.2011.MULTi.VFF.1080p.BluRay.x265-GRP"},
			SizeBytes: 5_000_000_000, CustomFormatScore: ptr(50),
			Quality: Quality{ID: 7, Name: "Bluray-1080p", Source: "bluray", Resolution: 1080, Modifier: "none"},
			Media: &Media{VideoCodec: "x265", VideoBitrate: 5_000_000, Width: 1920, Height: 800, DurationSeconds: 6000,
				Audio: []AudioTrack{{Language: "fre", Title: "VFF", Bitrate: 640_000}, {Language: "eng", Bitrate: 640_000}}},
		},
		&Profile{Name: "HD", AllowedQualities: map[int]bool{7: true, 6: false}, CutoffName: "Bluray-1080p",
			MinFormatScore: 0, CutoffFormatScore: 50},
		DefaultSettings()
}

func TestGoodMovieIsOK(t *testing.T) {
	m, f, p, s := good()
	res := Evaluate(m, &f, p, s)
	if res.Verdict != OK || len(res.Findings) != len(Rules) {
		t.Errorf("result = %+v", res)
	}
	for _, finding := range res.Findings {
		if finding.Status != Passed {
			t.Errorf("%s = %+v", finding.Rule, finding)
		}
	}
}

func TestRules(t *testing.T) {
	type edit func(*Movie, *File, *Profile, *Settings)
	noMedia := func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.Media = nil }
	quality := func(q Quality) edit { return func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.Quality = q } }
	names := func(names ...string) edit {
		return func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.Names = names }
	}
	audio := func(tracks ...AudioTrack) edit {
		return func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.Media.Audio = tracks }
	}
	video := func(codec string, kbps int64, w, h int) edit {
		return func(_ *Movie, f *File, _ *Profile, _ *Settings) {
			f.Media.VideoCodec, f.Media.VideoBitrate, f.Media.Width, f.Media.Height = codec, kbps*1000, w, h
		}
	}
	duration := func(runtime, seconds int) edit {
		return func(m *Movie, f *File, _ *Profile, _ *Settings) {
			m.RuntimeMinutes, f.Media.DurationSeconds = runtime, seconds
		}
	}
	score := func(v *int) edit { return func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.CustomFormatScore = v } }
	both := func(edits ...edit) edit {
		return func(m *Movie, f *File, p *Profile, s *Settings) {
			for _, e := range edits {
				e(m, f, p, s)
			}
		}
	}
	title := func(name string) edit { return func(m *Movie, _ *File, _ *Profile, _ *Settings) { m.Title = name } }

	tests := []struct {
		name string
		rule RuleID
		edit edit
		want Status
	}{
		{"cam", BadSource, quality(Quality{ID: 25, Name: "CAM", Source: "cam"}), Triggered},
		{"screener", BadSource, quality(Quality{ID: 28, Name: "DVDSCR", Source: "dvd", Modifier: "screener"}), Triggered},
		{"dvd", BadSource, quality(Quality{ID: 2, Name: "DVD", Source: "dvd"}), Passed},
		{"unknown quality", BadSource, quality(Quality{Name: "Unknown", Source: "unknown"}), NotEvaluable},

		{"half a movie", Truncated, duration(100, 3000), Triggered},
		{"just under", Truncated, duration(100, 5099), Triggered},
		{"exactly 85 %", Truncated, duration(100, 5100), Passed},
		{"PAL speed-up", Truncated, duration(100, 5760), Passed},
		{"longer cut", Truncated, duration(100, 9000), Passed},
		{"no runtime", Truncated, duration(0, 3000), NotEvaluable},
		{"no duration", Truncated, duration(100, 0), NotEvaluable},
		{"no media", Truncated, noMedia, NotEvaluable},

		{"3D", Is3D, names("Le.Phare.2011.3D.1080p.BluRay"), Triggered},
		{"H-SBS", Is3D, names("Le.Phare.2011.H-SBS.1080p"), Triggered},
		{"HOU in second name", Is3D, names("x", "Le Phare (2011) HOU.mkv"), Triggered},
		{"3D in the title", Is3D, both(title("Danse 3D"), names("Danse.3D.2011.1080p.BluRay")), Passed},
		{"3D in the title, no year", Is3D, both(title("Danse 3D"), names("danse 3d.mkv")), Passed},
		{"Auro-3D audio", Is3D, names("Le.Phare.2011.1080p.Auro-3D.x265"), Passed},
		{"not a token", Is3D, names("Le.Phare.2011.1080p-GRP3D"), Passed},
		{"no name", Is3D, names(), NotEvaluable},

		{"english only", MissingFrench, audio(AudioTrack{Language: "eng"}), Triggered},
		{"fra", MissingFrench, audio(AudioTrack{Language: "eng"}, AudioTrack{Language: "fra"}), Passed},
		{"french beside und", MissingFrench, audio(AudioTrack{Language: "und"}, AudioTrack{Language: "fre"}), Passed},
		{"und", MissingFrench, audio(AudioTrack{Language: "eng"}, AudioTrack{Language: "und"}), NotEvaluable},
		{"empty language", MissingFrench, audio(AudioTrack{}), NotEvaluable},
		{"no track", MissingFrench, audio(), NotEvaluable},
		{"no media", MissingFrench, noMedia, NotEvaluable},
		{"original version tag", MissingFrench, both(audio(AudioTrack{Language: "eng"}),
			func(m *Movie, _ *File, _ *Profile, s *Settings) { m.Tags, s.OriginalVersionTags = []int{4}, []int{4} }), Passed},
		{"french movie, single track", MissingFrench, both(audio(AudioTrack{Language: "fre"}),
			func(m *Movie, _ *File, _ *Profile, _ *Settings) { m.FrenchOriginal = true }), Passed},

		{"forbidden", QualityNotAllowed, quality(Quality{ID: 6, Name: "Bluray-720p"}), Triggered},
		{"allowed", QualityNotAllowed, quality(Quality{ID: 7}), Passed},
		{"not in profile", QualityNotAllowed, quality(Quality{ID: 99}), NotEvaluable},

		{"below min", CFBelowMin, score(ptr(-1)), Triggered},
		{"at min", CFBelowMin, score(ptr(0)), Passed},
		{"no score", CFBelowMin, score(nil), NotEvaluable},
		{"below cutoff", CFBelowCutoff, score(ptr(49)), Triggered},
		{"at cutoff", CFBelowCutoff, score(ptr(50)), Passed},
		{"no score", CFBelowCutoff, score(nil), NotEvaluable},

		{"cutoff not met", QualityCutoff, func(_ *Movie, f *File, _ *Profile, _ *Settings) { f.CutoffNotMet = true }, Triggered},
		{"cutoff met", QualityCutoff, nil, Passed},

		{"thin h264", LowBitrate, video("x264", 2000, 1920, 1080), Triggered},
		{"same bitrate in hevc", LowBitrate, video("HEVC", 2000, 1920, 1080), Passed},
		{"scope 1080p uses 1080p limits", LowBitrate, video("AVC", 2000, 1920, 800), Triggered},
		{"720p", LowBitrate, video("h264", 2000, 1280, 536), Passed},
		{"unknown codec", LowBitrate, video("", 2000, 1920, 1080), NotEvaluable},
		{"unknown resolution", LowBitrate, video("x264", 2000, 0, 0), NotEvaluable},
		{"nothing to estimate from", LowBitrate, both(video("x264", 0, 1920, 1080), duration(100, 0)), NotEvaluable},
		{"no media", LowBitrate, noMedia, NotEvaluable},

		{"huge", Oversized, video("x265", 40_000, 1920, 1080), Triggered},
		{"normal", Oversized, video("x265", 5_000, 1920, 1080), Passed},
		{"no media", Oversized, noMedia, NotEvaluable},

		{"720p sold as 1080p", ResolutionMismatch, video("x265", 5000, 1280, 720), Triggered},
		{"scope", ResolutionMismatch, video("x265", 5000, 1920, 800), Passed},
		{"4:3", ResolutionMismatch, video("x265", 5000, 1440, 1080), Passed},
		{"slightly cropped", ResolutionMismatch, video("x265", 5000, 1780, 960), Passed},
		{"SD announced", ResolutionMismatch, both(video("x265", 5000, 640, 272), quality(Quality{ID: 8, Resolution: 480})), Passed},
		{"DVD states no resolution", ResolutionMismatch, quality(Quality{ID: 2, Name: "DVD"}), NotEvaluable},
		{"unknown resolution", ResolutionMismatch, video("x265", 5000, 0, 0), NotEvaluable},
		{"no media", ResolutionMismatch, noMedia, NotEvaluable},

		{"VFQ track", VFQOnly, audio(AudioTrack{Language: "fre", Title: "VFQ AC3"}), Triggered},
		{"Québec track", VFQOnly, audio(AudioTrack{Language: "fre", Title: "Français (Québec)"}), Triggered},
		{"both tracks", VFQOnly, audio(AudioTrack{Language: "fre", Title: "VFQ"}, AudioTrack{Language: "fre", Title: "VFF"}), Passed},
		{"VFQ release", VFQOnly, both(audio(AudioTrack{Language: "fre"}), names("Le.Phare.2011.VFQ.1080p")), Triggered},
		{"VF2 release", VFQOnly, both(audio(AudioTrack{Language: "fre"}), names("Le.Phare.2011.MULTi.VF2.1080p")), Passed},
		{"no marker", VFQOnly, both(audio(AudioTrack{Language: "fre"}), names("Le.Phare.2011.FRENCH.1080p")), NotEvaluable},
		{"two tracks, one unmarked", VFQOnly, both(audio(AudioTrack{Language: "fre", Title: "VFQ"}, AudioTrack{Language: "fre"}),
			names("Le.Phare.2011.VFQ.1080p")), NotEvaluable},
		{"Canada in the title", VFQOnly, both(title("Oh Canada"), audio(AudioTrack{Language: "fre"}), names("Oh.Canada.2011.FRENCH")), NotEvaluable},
		{"french movie", VFQOnly, both(audio(AudioTrack{Language: "fre", Title: "VFQ"}),
			func(m *Movie, _ *File, _ *Profile, _ *Settings) { m.FrenchOriginal = true }), Passed},
		{"no french", VFQOnly, audio(AudioTrack{Language: "eng"}), NotEvaluable},
		{"no media", VFQOnly, noMedia, NotEvaluable},

		{"xvid", LegacyCodec, video("XviD", 1000, 720, 304), Triggered},
		{"vc1", LegacyCodec, video("VC1", 20_000, 1920, 1080), Triggered},
		{"av1", LegacyCodec, video("AV1", 3000, 1920, 1080), Passed},
		{"unknown codec", LegacyCodec, video("", 1000, 720, 304), NotEvaluable},

		{"h264", PlainH264, video("h264", 6000, 1920, 1080), Triggered},
		{"hevc", PlainH264, video("h265", 6000, 1920, 1080), Passed},
		{"no preference", PlainH264, both(video("h264", 6000, 1920, 1080),
			func(_ *Movie, _ *File, _ *Profile, s *Settings) { s.PreferHEVC = false }), Passed},
		{"no media", PlainH264, noMedia, NotEvaluable},
	}
	covered := map[RuleID]map[Status]bool{}
	for _, tt := range tests {
		if covered[tt.rule] == nil {
			covered[tt.rule] = map[Status]bool{}
		}
		covered[tt.rule][tt.want] = true
		t.Run(string(tt.rule)+"/"+tt.name, func(t *testing.T) {
			m, f, p, s := good()
			if tt.edit != nil {
				tt.edit(&m, &f, p, &s)
			}
			got := find(t, Evaluate(m, &f, p, s), tt.rule)
			if got.Status != tt.want {
				t.Fatalf("got %+v, want %s", got, tt.want)
			}
			if got.Status == Triggered && (got.Observed == "" || got.Expected == "") {
				t.Errorf("finding is not explained: %+v", got)
			}
			if got.Status == NotEvaluable && got.Note == "" {
				t.Error("no reason given")
			}
		})
	}
	// A missing profile makes every profile rule not evaluable.
	m, f, _, s := good()
	for _, rule := range []RuleID{QualityNotAllowed, CFBelowMin, CFBelowCutoff, QualityCutoff} {
		if got := find(t, Evaluate(m, &f, nil, s), rule); got.Status != NotEvaluable {
			t.Errorf("%s without a profile = %+v", rule, got)
		}
		covered[rule][NotEvaluable] = true
	}
	for _, rule := range Rules {
		if len(covered[rule.ID]) != 3 {
			t.Errorf("%s: only %v covered", rule.ID, covered[rule.ID])
		}
	}
}

func find(t *testing.T, res Result, rule RuleID) Finding {
	t.Helper()
	for _, f := range res.Findings {
		if f.Rule == rule {
			return f
		}
	}
	t.Fatalf("no finding for %s", rule)
	return Finding{}
}

func TestEstimatedBitrate(t *testing.T) {
	m, f, p, s := good()
	f.Media.VideoCodec, f.Media.VideoBitrate = "x264", 0
	// 3 GB over 6 000 s is 4 000 kb/s, minus 1 280 kb/s of audio.
	f.SizeBytes = 3_000_000_000
	got := find(t, Evaluate(m, &f, p, s), LowBitrate)
	if got.Status != Triggered || got.Observed != "2,7 Mb/s" || !strings.Contains(got.Note, "estimé") {
		t.Errorf("finding = %+v", got)
	}
	f.Media.Audio[1].Bitrate = 0
	if got := find(t, Evaluate(m, &f, p, s), LowBitrate); !strings.Contains(got.Note, "surévalué") {
		t.Errorf("finding = %+v", got)
	}
}

func TestVerdict(t *testing.T) {
	tests := map[string]struct {
		edit func(*Movie, *File, *Settings)
		want Verdict
	}{
		"critical wins over warning": {func(_ *Movie, f *File, _ *Settings) {
			f.CutoffNotMet, f.CustomFormatScore = true, ptr(-1)
		}, Redownload},
		"warning":                      {func(_ *Movie, f *File, _ *Settings) { f.CutoffNotMet = true }, Candidate},
		"info only":                    {func(_ *Movie, f *File, _ *Settings) { f.CustomFormatScore = ptr(1) }, OK},
		"no media":                     {func(_ *Movie, f *File, _ *Settings) { f.Media = nil }, Unknown},
		"no media but a warning":       {func(_ *Movie, f *File, _ *Settings) { f.Media, f.CutoffNotMet = nil, true }, Candidate},
		"critical rule not evaluable":  {func(m *Movie, _ *File, _ *Settings) { m.RuntimeMinutes = 0 }, Unknown},
		"unless that rule is disabled": {func(m *Movie, _ *File, s *Settings) { m.RuntimeMinutes, s.Severities[Truncated] = 0, Off }, OK},
		"warning rule not evaluable":   {func(_ *Movie, f *File, _ *Settings) { f.Media.VideoCodec = "" }, OK},
		"custom severity": {func(_ *Movie, f *File, s *Settings) {
			f.CutoffNotMet, s.Severities[QualityCutoff] = true, Critical
		}, Redownload},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, f, p, s := good()
			tt.edit(&m, &f, &s)
			if got := Evaluate(m, &f, p, s); got.Verdict != tt.want {
				t.Errorf("verdict = %s, want %s: %+v", got.Verdict, tt.want, got.Findings)
			}
		})
	}
	m, _, p, s := good()
	if got := Evaluate(m, nil, p, s); got.Verdict != Missing || len(got.Findings) != 0 {
		t.Errorf("no file = %+v", got)
	}
}
