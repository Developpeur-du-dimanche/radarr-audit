package audit

import (
	"slices"
	"testing"
)

func TestCompare(t *testing.T) {
	hd := Quality{ID: 7, Name: "Bluray-1080p", Source: "bluray", Resolution: 1080, Modifier: "none"}
	release := func(title string, gigabytes float64, languages ...string) ReleaseInfo {
		return ReleaseInfo{Title: "Le.Phare.2011." + title, SizeBytes: int64(gigabytes * 1e9), Quality: hd, Score: 50, Languages: languages}
	}
	english := func(f *File) { f.Media.Audio = []AudioTrack{{Language: "eng"}} }
	h264 := func(f *File) { f.Media.VideoCodec = "x264"; f.Media.VideoBitrate = 6_000_000 }
	cam := func(f *File) { f.Quality = Quality{ID: 25, Name: "CAM", Source: "cam"} }

	tests := map[string]struct {
		edit        func(*File)
		release     ReleaseInfo
		fixes       []RuleID
		introduces  []RuleID
		unsure      []RuleID
		notes       int
		recommended bool
	}{
		"nothing to fix":        {func(*File) {}, release("MULTi.VFF.1080p.BluRay.x265", 5, "French"), nil, nil, nil, 0, false},
		"brings French":         {english, release("MULTi.VFF.1080p.BluRay.x265", 5, "English"), []RuleID{MissingFrench}, nil, nil, 0, true},
		"MULTi alone is vague":  {english, release("MULTi.1080p.BluRay.x265", 5, "English"), nil, nil, []RuleID{MissingFrench}, 0, false},
		"VOSTFR is not French":  {english, release("VOSTFR.1080p.BluRay.x265", 5, "English"), nil, nil, nil, 0, false},
		"loses French":          {cam, release("1080p.BluRay.x265", 5, "English"), []RuleID{BadSource, QualityNotAllowed}, []RuleID{MissingFrench}, nil, 0, false},
		"HEVC only is optional": {h264, release("VFF.1080p.BluRay.x265", 5, "French"), []RuleID{PlainH264}, nil, nil, 0, false},
		"HEVC far too heavy":    {h264, release("VFF.1080p.BluRay.x265", 9, "French"), nil, nil, nil, 1, false},
		"fixes, but is huge":    {english, release("VFF.1080p.BluRay.x265", 40, "French"), []RuleID{MissingFrench}, []RuleID{Oversized}, nil, 0, false},
		"duration is unknown": {func(f *File) { f.Media.DurationSeconds = 600 }, release("VFF.1080p.BluRay.x265", 5, "French"),
			nil, nil, []RuleID{Truncated}, 0, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, f, p, s := good()
			p.CutoffFormatScore = 0
			p.AllowedQualities[25] = false
			tt.edit(&f)
			got := Compare(m, &f, tt.release, p, s)
			ids := func(in []Finding) (out []RuleID) {
				for _, f := range in {
					out = append(out, f.Rule)
				}
				return out
			}
			if !slices.Equal(ids(got.Fixes), tt.fixes) || !slices.Equal(ids(got.Introduces), tt.introduces) ||
				!slices.Equal(ids(got.Unsure), tt.unsure) || len(got.Notes) != tt.notes || got.Recommended() != tt.recommended {
				t.Errorf("fixes = %v, introduces = %v, unsure = %v, notes = %q, recommended = %v",
					ids(got.Fixes), ids(got.Introduces), ids(got.Unsure), got.Notes, got.Recommended())
			}
		})
	}
	m, _, p, s := good()
	if got := Compare(m, nil, release("VFF.1080p.BluRay.x265", 5, "French"), p, s); len(got.Fixes) != 0 || len(got.Introduces) != 0 {
		t.Errorf("without a file = %+v", got)
	}
}
