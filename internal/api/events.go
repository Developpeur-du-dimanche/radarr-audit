package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const (
	eventInterval = 500 * time.Millisecond
	keepAlive     = 20 * time.Second // below the usual proxy timeouts
)

// scanEvents streams the same document as GET /api/scan each time it changes.
// Few browsers are connected at once, so polling the state is enough.
func (s *server) scanEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would hold the events back
	flush := http.NewResponseController(w).Flush

	ticker := time.NewTicker(eventInterval)
	defer ticker.Stop()
	var last []byte
	var lastWrite time.Time
	for {
		state, err := s.scanState(r.Context())
		if err != nil {
			if r.Context().Err() == nil {
				s.Log.Error("suivi du scan interrompu", "erreur", err)
			}
			return // the browser reconnects by itself
		}
		payload, err := json.Marshal(state)
		if err != nil {
			s.Log.Error("suivi du scan interrompu", "erreur", err)
			return
		}
		message := ""
		if !bytes.Equal(payload, last) {
			message = fmt.Sprintf("data: %s\n\n", payload)
		} else if time.Since(lastWrite) > keepAlive {
			message = ": ping\n\n"
		}
		if message != "" {
			if _, err := fmt.Fprint(w, message); err != nil || flush() != nil {
				return
			}
			last, lastWrite = payload, time.Now()
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.Done: // otherwise the open stream would delay the shutdown
			return
		case <-ticker.C:
		}
	}
}
