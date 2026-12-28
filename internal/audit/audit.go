package audit

// RuleID is a stable identifier: it is stored and used in URLs.
type RuleID string

const (
	BadSource          RuleID = "bad_source"
	Truncated          RuleID = "truncated"
	Is3D               RuleID = "is_3d"
	MissingFrench      RuleID = "missing_french"
	QualityNotAllowed  RuleID = "quality_not_allowed"
	CFBelowMin         RuleID = "cf_below_min"
	QualityCutoff      RuleID = "quality_cutoff"
	LowBitrate         RuleID = "low_bitrate"
	ResolutionMismatch RuleID = "resolution_mismatch"
	Oversized          RuleID = "oversized"
	VFQOnly            RuleID = "vfq_only"
	LegacyCodec        RuleID = "legacy_codec"
	PlainH264          RuleID = "h264"
	CFBelowCutoff      RuleID = "cf_below_cutoff"
)

// Rule describes one check. Check only fills Status, Observed, Expected and Note.
type Rule struct {
	ID              RuleID
	Label           string
	DefaultSeverity Severity
	Check           func(Movie, File, *Profile, Settings) Finding
}

// Rules is the catalogue, in display order.
var Rules = []Rule{
	{BadSource, "Source de mauvaise qualité", Critical, checkBadSource},
	{Truncated, "Fichier tronqué", Critical, checkTruncated},
	{Is3D, "Version 3D", Critical, check3D},
	{MissingFrench, "Piste française absente", Critical, checkMissingFrench},
	{QualityNotAllowed, "Qualité non autorisée par le profil", Critical, checkQualityNotAllowed},
	{CFBelowMin, "Score sous le minimum du profil", Critical, checkCFBelowMin},
	{QualityCutoff, "Qualité cible non atteinte", Warning, checkQualityCutoff},
	{LowBitrate, "Débit vidéo faible", Warning, checkLowBitrate},
	{ResolutionMismatch, "Résolution inférieure à l'annonce", Warning, checkResolutionMismatch},
	{Oversized, "Fichier surdimensionné", Warning, checkOversized},
	{VFQOnly, "Uniquement en VFQ", Warning, checkVFQOnly},
	{LegacyCodec, "Codec obsolète", Warning, checkLegacyCodec},
	{PlainH264, "H.264 au lieu de HEVC", Info, checkH264},
	{CFBelowCutoff, "Score cible non atteint", Info, checkCFBelowCutoff},
}

// LabelOf returns the display name of a rule.
func LabelOf(id RuleID) string {
	for _, r := range Rules {
		if r.ID == id {
			return r.Label
		}
	}
	return string(id)
}

// Evaluate audits one movie. A nil file means the movie has none, a nil profile
// that it is unknown.
func Evaluate(m Movie, f *File, p *Profile, s Settings) Result {
	if f == nil {
		return Result{Verdict: Missing}
	}
	var res Result
	for _, rule := range Rules {
		severity := s.Severities[rule.ID]
		if severity == "" {
			severity = rule.DefaultSeverity
		}
		if severity == Off {
			continue
		}
		finding := rule.Check(m, *f, p, s)
		finding.Rule, finding.Severity, finding.Accepted = rule.ID, severity, f.Accepted.covers(rule.ID)
		res.Findings = append(res.Findings, finding)
	}
	res.Verdict = verdict(res.Findings, f.Media != nil || f.Accepted.All)
	return res
}

// verdict never says OK when a critical defect could not be ruled out.
func verdict(findings []Finding, analysed bool) Verdict {
	var critical, warning bool
	unsure := !analysed
	for _, f := range findings {
		switch {
		case f.Accepted:
		case f.Status == Triggered && f.Severity == Critical:
			critical = true
		case f.Status == Triggered && f.Severity == Warning:
			warning = true
		case f.Status == NotEvaluable && f.Severity == Critical:
			unsure = true
		}
	}
	switch {
	case critical:
		return Redownload
	case warning:
		return Candidate
	case unsure:
		return Unknown
	}
	return OK
}
