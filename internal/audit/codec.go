package audit

import "strings"

// CodecFamily groups codecs of similar efficiency.
type CodecFamily string

const (
	H264   CodecFamily = "h264"
	HEVC   CodecFamily = "hevc"
	AV1    CodecFamily = "av1"
	Legacy CodecFamily = "legacy"
)

type codec struct {
	name   string
	family CodecFamily
}

// codecs maps the names Radarr produces (MediaInfoFormatter.FormatVideoCodec),
// in lower case. Radarr gives "" when it does not recognise a codec.
var codecs = map[string]codec{
	"x264": {"H.264", H264}, "h264": {"H.264", H264}, "avc": {"H.264", H264},
	"x265": {"HEVC", HEVC}, "h265": {"HEVC", HEVC}, "hevc": {"HEVC", HEVC},
	"vp9":  {"VP9", HEVC},
	"av1":  {"AV1", AV1},
	"x266": {"VVC", AV1}, "h266": {"VVC", AV1}, "vvc": {"VVC", AV1},
	"mpeg": {"MPEG-1", Legacy}, "mpeg2": {"MPEG-2", Legacy},
	"xvid": {"XviD", Legacy}, "divx": {"DivX", Legacy},
	"vc1": {"VC-1", Legacy}, "wmv": {"WMV", Legacy},
}

// CodecName returns one display name per codec, whatever the encoder. Unknown
// codecs are returned unchanged.
func CodecName(raw string) string {
	if c, ok := codecs[strings.ToLower(raw)]; ok {
		return c.name
	}
	return raw
}

func familyOf(raw string) (CodecFamily, bool) {
	c, ok := codecs[strings.ToLower(raw)]
	return c.family, ok
}
