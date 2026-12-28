package audit

import (
	"errors"
	"fmt"
	"slices"
)

const maxBitrate = 1_000_000 // kb/s

// Validate reports the first unusable value. Every rule and threshold must be
// present: a missing threshold would silently disable a rule.
func (s Settings) Validate() error {
	for id, severity := range s.Severities {
		if !slices.ContainsFunc(Rules, func(r Rule) bool { return r.ID == id }) {
			return fmt.Errorf("règle inconnue : %q", string(id))
		}
		if !slices.Contains([]Severity{Critical, Warning, Info, Off}, severity) {
			return fmt.Errorf("sévérité inconnue pour « %s » : %q", LabelOf(id), string(severity))
		}
	}
	for _, r := range Rules {
		if s.Severities[r.ID] == "" {
			return fmt.Errorf("sévérité manquante pour « %s »", r.Label)
		}
	}
	// Written so that NaN is refused too.
	if !(s.MinDurationRatio >= 0.1 && s.MinDurationRatio <= 1) {
		return errors.New("la durée minimale doit être comprise entre 10 et 100 %")
	}
	if !(s.MaxHEVCSizeRatio >= 1 && s.MaxHEVCSizeRatio <= 20) {
		return errors.New("le rapport de taille HEVC doit être compris entre 1 et 20")
	}
	for codec, resolutions := range DefaultSettings().Bitrates {
		for resolution := range resolutions {
			limits, ok := s.Bitrates[codec][resolution]
			if !ok {
				return fmt.Errorf("seuils de débit manquants pour %s %s", codec, resolution)
			}
			if limits.Min < 0 || limits.Max <= limits.Min || limits.Max > maxBitrate {
				return fmt.Errorf("débits invalides pour %s %s : le maximum doit dépasser le minimum", codec, resolution)
			}
		}
	}
	return nil
}
