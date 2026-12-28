package scan

import (
	"strconv"
	"strings"

	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

func mapSlice[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func mapLanguage(l *radarr.Language) string {
	if l == nil {
		return ""
	}
	return l.Name
}

func mapLanguages(in []radarr.Language) []string {
	return mapSlice(in, func(l radarr.Language) string { return l.Name })
}

func mapQuality(q radarr.Quality) store.Quality {
	return store.Quality{ID: q.ID, Name: q.Name, Source: q.Source, Resolution: q.Resolution, Modifier: q.Modifier}
}

func mapQualityModel(m radarr.QualityModel) store.Quality {
	q := mapQuality(m.Quality)
	q.Version, q.Real, q.Repack = m.Revision.Version, m.Revision.Real, m.Revision.IsRepack
	return q
}

func mapProfile(p radarr.QualityProfile) store.QualityProfile {
	return store.QualityProfile{
		ID: p.ID, Name: p.Name, UpgradeAllowed: p.UpgradeAllowed, Cutoff: p.Cutoff,
		MinFormatScore: p.MinFormatScore, CutoffFormatScore: p.CutoffFormatScore,
		Language: mapLanguage(p.Language), Items: mapSlice(p.Items, mapProfileItem),
	}
}

func mapProfileItem(i radarr.QualityProfileItem) store.ProfileItem {
	if i.Quality != nil {
		return store.ProfileItem{ID: i.Quality.ID, Name: i.Quality.Name, Allowed: i.Allowed,
			Qualities: []store.Quality{mapQuality(*i.Quality)}}
	}
	out := store.ProfileItem{ID: i.ID, Name: i.Name, Allowed: i.Allowed, Qualities: []store.Quality{}}
	for _, child := range i.Items {
		if child.Quality != nil {
			out.Qualities = append(out.Qualities, mapQuality(*child.Quality))
		}
	}
	return out
}

func mapMovie(m radarr.Movie) store.Movie {
	return store.Movie{
		ID: m.ID, Title: m.Title, OriginalTitle: m.OriginalTitle, SortTitle: m.SortTitle,
		OriginalLanguage: mapLanguage(m.OriginalLanguage), Year: m.Year, RuntimeMinutes: m.Runtime,
		QualityProfileID: m.QualityProfileID, Monitored: m.Monitored, TitleSlug: m.TitleSlug,
		TmdbID: m.TmdbID, Tags: append([]int{}, m.Tags...), AddedAt: m.Added,
		Genres: append([]string{}, m.Genres...), RootFolder: m.RootFolderPath,
	}
}

func mapFile(f radarr.MovieFile) store.MovieFile {
	return store.MovieFile{
		ID: f.ID, MovieID: f.MovieID, RelativePath: f.RelativePath, SizeBytes: f.Size, AddedAt: f.DateAdded,
		SceneName: f.SceneName, ReleaseGroup: f.ReleaseGroup, Edition: f.Edition,
		Languages: mapLanguages(f.Languages), Quality: mapQualityModel(f.Quality),
		CustomFormats:     mapSlice(f.CustomFormats, func(c radarr.CustomFormat) string { return c.Name }),
		CustomFormatScore: f.CustomFormatScore, QualityCutoffNotMet: f.QualityCutoffNotMet,
		MediaInfo: mapMediaInfo(f.MediaInfo),
	}
}

func mapMediaInfo(m *radarr.MediaInfo) *store.MediaInfo {
	if m == nil {
		return nil
	}
	width, height := parseResolution(m.Resolution)
	return &store.MediaInfo{
		VideoCodec: m.VideoCodec, VideoBitrate: m.VideoBitrate, VideoBitDepth: m.VideoBitDepth, VideoFps: m.VideoFps,
		DynamicRange: m.VideoDynamicRange, DynamicRangeType: m.VideoDynamicRangeType,
		Width: width, Height: height, DurationSeconds: parseRunTime(m.RunTime), ScanType: m.ScanType,
		Audio: mapAudio(m), Subtitles: mapSubtitles(m),
	}
}

// mapAudio falls back to the flat fields when Radarr predates audioStreams.
// There, codec, bitrate and channels describe the primary (first) track only.
func mapAudio(m *radarr.MediaInfo) []store.AudioTrack {
	if m.AudioStreams != nil {
		return mapSlice(m.AudioStreams, func(s radarr.AudioStream) store.AudioTrack {
			return store.AudioTrack{Language: s.Language, Codec: s.Codec, Bitrate: s.Bitrate, Channels: s.Channels, Title: s.Title}
		})
	}
	if m.AudioLanguages == "" && m.AudioCodec == "" {
		return []store.AudioTrack{}
	}
	tracks := mapSlice(strings.Split(m.AudioLanguages, "/"), func(lang string) store.AudioTrack {
		return store.AudioTrack{Language: strings.TrimSpace(lang)}
	})
	tracks[0].Codec, tracks[0].Bitrate, tracks[0].Channels = m.AudioCodec, m.AudioBitrate, m.AudioChannels
	return tracks
}

func mapSubtitles(m *radarr.MediaInfo) []store.SubtitleTrack {
	if m.SubtitleStreams != nil {
		return mapSlice(m.SubtitleStreams, func(s radarr.SubtitleStream) store.SubtitleTrack {
			return store.SubtitleTrack{Language: s.Language, Title: s.Title, Forced: s.Forced}
		})
	}
	if m.Subtitles == "" {
		return []store.SubtitleTrack{}
	}
	return mapSlice(strings.Split(m.Subtitles, "/"), func(lang string) store.SubtitleTrack {
		return store.SubtitleTrack{Language: strings.TrimSpace(lang)}
	})
}

func mapHistory(h radarr.HistoryRecord) store.HistoryEvent {
	return store.HistoryEvent{
		ID: h.ID, MovieID: h.MovieID, EventType: h.EventType, Date: h.Date, SourceTitle: h.SourceTitle,
		DownloadID: h.DownloadID, Quality: mapQualityModel(h.Quality), Languages: mapLanguages(h.Languages), Data: h.Data,
	}
}

// parseResolution reads "1920x800". Unreadable values give 0, 0 (unknown).
func parseResolution(raw string) (width, height int) {
	w, h, ok := strings.Cut(raw, "x")
	if !ok {
		return 0, 0
	}
	width, errW := strconv.Atoi(strings.TrimSpace(w))
	height, errH := strconv.Atoi(strings.TrimSpace(h))
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0
	}
	return width, height
}

// parseRunTime reads "1:52:03" or "52:03" as seconds, 0 meaning unknown.
func parseRunTime(raw string) int {
	parts := strings.Split(raw, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return total
}
