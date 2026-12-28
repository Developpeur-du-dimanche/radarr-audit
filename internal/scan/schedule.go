package scan

import (
	"context"
	"time"

	"radarr-audit/internal/store"
)

// RunEvery starts a scan each interval until ctx is done. The delay counts from
// the last attempt, so restarting the application does not trigger extra scans.
func (s *Scanner) RunEvery(ctx context.Context, interval time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.nextDelay(ctx, interval, time.Now())):
		}
		if _, _, err := s.Start(ctx, false); err != nil {
			s.log.Error("scan planifié impossible", "erreur", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}
}

func (s *Scanner) nextDelay(ctx context.Context, interval time.Duration, now time.Time) time.Duration {
	var last time.Time
	if p := s.Current(); p != nil {
		last = p.StartedAt
	}
	for _, status := range []store.ScanStatus{store.ScanSucceeded, store.ScanFailed} {
		scan, err := s.store.LastScan(ctx, status)
		if err != nil {
			s.log.Error("lecture du dernier scan impossible", "erreur", err)
			return interval
		}
		if scan != nil && scan.StartedAt.After(last) {
			last = scan.StartedAt
		}
	}
	// The upper bound guards against a last scan dated in the future.
	return min(max(last.Add(interval).Sub(now), 0), interval)
}
