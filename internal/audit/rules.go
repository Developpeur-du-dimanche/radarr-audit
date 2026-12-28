package audit

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func notEvaluable(why string) Finding { return Finding{Status: NotEvaluable, Note: why} }

// result builds the finding of a rule that could be evaluated.
func result(triggered bool, observed, expected string) Finding {
	f := Finding{Status: Passed, Observed: observed, Expected: expected}
	if triggered {
		f.Status = Triggered
	}
	return f
}

const (
	noMedia   = "fichier jamais analysé par Radarr"
	noProfile = "profil de qualité introuvable"
	noScore   = "score non fourni par Radarr"
)

var badSources = []string{"cam", "telesync", "telecine", "workprint"}

func checkBadSource(_ Movie, f File, _ *Profile, _ Settings) Finding {
	if f.Quality.ID == 0 {
		return notEvaluable("qualité inconnue de Radarr")
	}
	bad := slices.Contains(badSources, f.Quality.Source) || f.Quality.Modifier == "screener"
	return result(bad, f.Quality.Name, "ni CAM, telesync, telecine, workprint ou screener")
}

func checkTruncated(m Movie, f File, _ *Profile, s Settings) Finding {
	switch {
	case m.RuntimeMinutes <= 0:
		return notEvaluable("durée officielle inconnue")
	case f.Media == nil:
		return notEvaluable(noMedia)
	case f.Media.DurationSeconds <= 0:
		return notEvaluable("durée du fichier inconnue")
	}
	official := m.RuntimeMinutes * 60
	minimum := float64(official) * s.MinDurationRatio
	return result(float64(f.Media.DurationSeconds) < minimum,
		formatDuration(f.Media.DurationSeconds),
		fmt.Sprintf("au moins %s (%.0f %% de %s)", formatDuration(int(minimum)), s.MinDurationRatio*100, formatDuration(official)))
}

var (
	// "Auro-3D" is an audio format.
	auro3D   = regexp.MustCompile(`(?i)auro[-._ ]?3d`)
	marker3D = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(3d|(?:h|half|full)[-._ ]?(?:sbs|ou))(?:$|[^a-z0-9])`)
)

func check3D(m Movie, f File, _ *Profile, _ Settings) Finding {
	if len(f.Names) == 0 {
		return notEvaluable("nom de release et de fichier inconnus")
	}
	for _, name := range f.Names {
		if found := marker3D.FindStringSubmatch(auro3D.ReplaceAllString(withoutTitle(name, m), "")); found != nil {
			return result(true, "marqueur « "+found[1]+" » dans "+name, "version 2D")
		}
	}
	return result(false, "aucun marqueur 3D", "version 2D")
}

// withoutTitle drops the title from a release name, so that a movie called
// "Danse 3D" is not taken for a 3D release. Release names put the title before
// the year.
func withoutTitle(name string, m Movie) string {
	for _, year := range []int{m.Year, m.Year - 1, m.Year + 1} {
		if year <= 1 {
			continue
		}
		if i := strings.LastIndex(name, strconv.Itoa(year)); i >= 0 {
			return name[i+4:]
		}
	}
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" ._-()[]:'’,", r) })
	}
	nameWords := words(name)
	for _, title := range []string{m.Title, m.OriginalTitle} {
		titleWords := words(title)
		if n := len(titleWords); n > 0 && n <= len(nameWords) && slices.EqualFunc(titleWords, nameWords[:n], strings.EqualFold) {
			return strings.Join(nameWords[n:], " ")
		}
	}
	return name
}

type trackLanguage int

const (
	otherLanguage trackLanguage = iota
	french
	unknownLanguage
)

func languageOf(t AudioTrack) trackLanguage {
	switch lang := strings.ToLower(strings.TrimSpace(t.Language)); lang {
	case "fre", "fra", "fr":
		return french
	case "", "und", "mis", "mul":
		return unknownLanguage
	default:
		if strings.HasPrefix(lang, "fr-") {
			return french
		}
		return otherLanguage
	}
}

func checkMissingFrench(m Movie, f File, _ *Profile, s Settings) Finding {
	const expected = "au moins une piste française"
	if slices.ContainsFunc(m.Tags, func(tag int) bool { return slices.Contains(s.OriginalVersionTags, tag) }) {
		return Finding{Status: Passed, Expected: expected, Note: "film voulu en version originale (tag Radarr)"}
	}
	if f.Media == nil {
		return notEvaluable(noMedia)
	}
	if len(f.Media.Audio) == 0 {
		return notEvaluable("aucune piste audio détectée")
	}
	var languages []string
	unknown := false
	for _, track := range f.Media.Audio {
		switch languageOf(track) {
		case french:
			return result(false, "piste française présente", expected)
		case unknownLanguage:
			unknown = true
		}
		languages = append(languages, track.Language)
	}
	if unknown {
		return notEvaluable("au moins une piste audio n'indique pas sa langue")
	}
	return result(true, "pistes : "+strings.Join(languages, ", "), expected)
}

func checkQualityNotAllowed(_ Movie, f File, p *Profile, _ Settings) Finding {
	if p == nil {
		return notEvaluable(noProfile)
	}
	allowed, known := p.AllowedQualities[f.Quality.ID]
	if !known {
		return notEvaluable("qualité absente du profil " + p.Name)
	}
	return result(!allowed, f.Quality.Name, "qualité autorisée par le profil "+p.Name)
}

func checkCFBelowMin(_ Movie, f File, p *Profile, _ Settings) Finding {
	if p == nil {
		return notEvaluable(noProfile)
	}
	return checkScore(f, p.MinFormatScore)
}

func checkCFBelowCutoff(_ Movie, f File, p *Profile, _ Settings) Finding {
	if p == nil {
		return notEvaluable(noProfile)
	}
	return checkScore(f, p.CutoffFormatScore)
}

func checkScore(f File, minimum int) Finding {
	if f.CustomFormatScore == nil {
		return notEvaluable(noScore)
	}
	return result(*f.CustomFormatScore < minimum,
		"score "+strconv.Itoa(*f.CustomFormatScore), "score d'au moins "+strconv.Itoa(minimum))
}

func checkQualityCutoff(_ Movie, f File, p *Profile, _ Settings) Finding {
	if p == nil {
		return notEvaluable(noProfile)
	}
	return result(f.CutoffNotMet, f.Quality.Name, "au moins "+p.CutoffName)
}

func checkLowBitrate(_ Movie, f File, _ *Profile, s Settings) Finding {
	return checkBitrate(f, s, "au moins",
		func(kbps int64, r BitrateRange) bool { return kbps < r.Min }, func(r BitrateRange) int64 { return r.Min })
}

func checkOversized(_ Movie, f File, _ *Profile, s Settings) Finding {
	return checkBitrate(f, s, "au plus",
		func(kbps int64, r BitrateRange) bool { return kbps > r.Max }, func(r BitrateRange) int64 { return r.Max })
}

func checkBitrate(f File, s Settings, bound string, bad func(int64, BitrateRange) bool, limit func(BitrateRange) int64) Finding {
	if f.Media == nil {
		return notEvaluable(noMedia)
	}
	family, ok := familyOf(f.Media.VideoCodec)
	if !ok {
		return notEvaluable("codec vidéo non reconnu")
	}
	resolution, ok := resolutionOf(f.Media.Width, f.Media.Height)
	if !ok {
		return notEvaluable("résolution inconnue")
	}
	limits, ok := s.Bitrates[family][resolution]
	if !ok {
		return notEvaluable("aucun seuil défini pour ce codec et cette résolution")
	}
	bitrate, note := videoBitrate(f)
	if bitrate <= 0 {
		return notEvaluable("débit vidéo inconnu et impossible à estimer")
	}
	res := result(bad(bitrate/1000, limits), formatBitrate(bitrate/1000),
		fmt.Sprintf("%s %s en %s %s", bound, formatBitrate(limit(limits)), CodecName(f.Media.VideoCodec), resolution))
	res.Note = note
	return res
}

// videoBitrate returns bits per second. Radarr often reports 0: the bitrate is
// then estimated from the size, and note says so.
func videoBitrate(f File) (bitrate int64, note string) {
	if f.Media.VideoBitrate > 0 {
		return f.Media.VideoBitrate, ""
	}
	if f.SizeBytes <= 0 || f.Media.DurationSeconds <= 0 {
		return 0, ""
	}
	bitrate = f.SizeBytes * 8 / int64(f.Media.DurationSeconds)
	note = "débit estimé d'après la taille et la durée"
	for _, track := range f.Media.Audio {
		bitrate -= track.Bitrate
		if track.Bitrate <= 0 {
			note = "débit estimé d'après la taille et la durée, surévalué car le débit audio est incomplet"
		}
	}
	return bitrate, note
}

// nominal sizes, largest first.
var nominal = []struct {
	name          Resolution
	lines         int
	width, height int
}{{UHD, 2160, 3840, 2160}, {HD, 1080, 1920, 1080}, {HD720, 720, 1280, 720}}

// reaches accepts a match on either dimension, since cropping black bars only
// reduces one: 1920x800 and 1440x1080 are both 1080p. The 15 % tolerance covers
// slightly cropped sources.
func reaches(width, height, wantWidth, wantHeight int) bool {
	return width*100 >= wantWidth*85 || height*100 >= wantHeight*85
}

func resolutionOf(width, height int) (Resolution, bool) {
	if width <= 0 || height <= 0 {
		return "", false
	}
	for _, n := range nominal {
		if reaches(width, height, n.width, n.height) {
			return n.name, true
		}
	}
	return SD, true
}

// ResolutionName classifies actual dimensions, "" meaning unknown.
func ResolutionName(width, height int) string {
	name, _ := resolutionOf(width, height)
	return string(name)
}

func checkResolutionMismatch(_ Movie, f File, _ *Profile, _ Settings) Finding {
	switch {
	case f.Media == nil:
		return notEvaluable(noMedia)
	case f.Media.Width <= 0 || f.Media.Height <= 0:
		return notEvaluable("résolution inconnue")
	case f.Quality.Resolution <= 0:
		return notEvaluable("la qualité " + f.Quality.Name + " n'annonce pas de résolution")
	}
	observed := fmt.Sprintf("%dx%d", f.Media.Width, f.Media.Height)
	for _, n := range nominal {
		if n.lines == f.Quality.Resolution {
			return result(!reaches(f.Media.Width, f.Media.Height, n.width, n.height), observed,
				fmt.Sprintf("proche de %dx%d (%s)", n.width, n.height, f.Quality.Name))
		}
	}
	return result(false, observed, f.Quality.Name) // SD: nothing lower to detect
}

var (
	vfqMarker = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:vfq|qu[eé]b[eé]c\pL*|canad\pL*)(?:$|[^\pL\pN])`)
	// Any other explicit French version. VF2 means VFF + VFQ.
	vffMarker = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:vff|vfi|vf2|vof|truefrench|france|europ\pL*|parisi\pL*)(?:$|[^\pL\pN])`)
)

func checkVFQOnly(m Movie, f File, _ *Profile, _ Settings) Finding {
	const expected = "une piste VFF ou VFI"
	if m.FrenchOriginal {
		return Finding{Status: Passed, Expected: expected, Note: "film tourné en français"}
	}
	if f.Media == nil {
		return notEvaluable(noMedia)
	}
	var tracks []AudioTrack
	for _, track := range f.Media.Audio {
		if languageOf(track) == french {
			tracks = append(tracks, track)
		}
	}
	if len(tracks) == 0 {
		return notEvaluable("aucune piste française identifiée")
	}
	vfq := 0
	for _, track := range tracks {
		switch {
		case vffMarker.MatchString(track.Title):
			return result(false, "piste « "+track.Title+" »", expected)
		case vfqMarker.MatchString(track.Title):
			vfq++
		}
	}
	if vfq == len(tracks) {
		return result(true, "piste « "+tracks[0].Title+" »", expected)
	}
	// Without a track title, the release name speaks for a single track only.
	if len(tracks) == 1 {
		for _, name := range f.Names {
			tail := withoutTitle(name, m)
			switch {
			case vffMarker.MatchString(tail):
				return result(false, "release "+name, expected)
			case vfqMarker.MatchString(tail):
				return result(true, "release "+name, expected)
			}
		}
	}
	return notEvaluable("version française non précisée")
}

func checkLegacyCodec(_ Movie, f File, _ *Profile, _ Settings) Finding {
	return checkCodec(f, Legacy, "H.264, HEVC ou AV1")
}

func checkH264(_ Movie, f File, _ *Profile, s Settings) Finding {
	if !s.PreferHEVC {
		return Finding{Status: Passed, Note: "préférence HEVC désactivée"}
	}
	return checkCodec(f, H264, "HEVC de préférence")
}

func checkCodec(f File, bad CodecFamily, expected string) Finding {
	if f.Media == nil {
		return notEvaluable(noMedia)
	}
	family, ok := familyOf(f.Media.VideoCodec)
	if !ok {
		return notEvaluable("codec vidéo non reconnu")
	}
	return result(family == bad, CodecName(f.Media.VideoCodec), expected)
}

func formatDuration(seconds int) string {
	return fmt.Sprintf("%d h %02d", seconds/3600, seconds%3600/60)
}

func formatBitrate(kbps int64) string {
	return strings.Replace(fmt.Sprintf("%.1f Mb/s", float64(kbps)/1000), ".", ",", 1)
}
