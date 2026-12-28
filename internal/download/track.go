package download

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

const (
	// Radarr needs up to a minute or two to notice a download.
	unconfirmedLimit = 5 * time.Minute  // no sign that Radarr took the request
	vanishedLimit    = 30 * time.Minute // grabbed, but gone from the queue
)

// observation is what Radarr says about the movie of an action.
type observation struct {
	events      []radarr.HistoryRecord
	queue       []radarr.QueueItem
	commandDone bool          // automatic search finished
	silence     time.Duration // since the action was last seen in the queue
}

// advance returns the action updated with what was observed. It is pure.
//
// Success is the import, not the grab: only an import event gives IMPORTED.
func advance(a store.Action, o observation) store.Action {
	events := slices.Clone(o.events)
	events = slices.DeleteFunc(events, func(e radarr.HistoryRecord) bool { return e.ID <= a.LastHistoryID })
	slices.SortFunc(events, func(x, y radarr.HistoryRecord) int { return x.ID - y.ID })

	grabbed := false
	for _, e := range events {
		if e.EventType != "grabbed" || (a.Kind == store.ActionGrab && !strings.EqualFold(e.SourceTitle, a.Release)) {
			continue
		}
		grabbed = true
		a.DownloadID = cmp.Or(a.DownloadID, e.DownloadID)
		if a.Release == "" { // chosen by the automatic search
			a.Release, a.Quality, a.Indexer = e.SourceTitle, e.Quality.Quality.Name, e.Data["indexer"]
			a.SizeBytes, _ = strconv.ParseInt(e.Data["size"], 10, 64)
		}
		break
	}

	same := func(downloadID, title string) bool {
		if a.DownloadID != "" && downloadID != "" {
			return strings.EqualFold(a.DownloadID, downloadID)
		}
		return a.Release != "" && strings.EqualFold(a.Release, title)
	}
	for _, e := range events {
		if !same(e.DownloadID, e.SourceTitle) {
			continue
		}
		switch e.EventType {
		case "downloadFolderImported":
			return finish(a, store.StateImported, "")
		case "downloadFailed":
			return finish(a, store.StateFailed, cmp.Or(e.Data["message"], "téléchargement échoué"))
		case "downloadIgnored":
			return finish(a, store.StateIgnored, cmp.Or(e.Data["message"], "retiré de la file sans import"))
		}
	}

	for _, item := range o.queue {
		// Before the grab, an automatic search may hold the release back (delay
		// profile): it is then in the queue without any event.
		if same(item.DownloadID, item.Title) || (a.Kind == store.ActionAutoSearch && !grabbed && a.DownloadID == "") {
			return inQueue(a, item)
		}
	}

	switch {
	case a.Kind == store.ActionAutoSearch && !grabbed && a.DownloadID == "":
		if o.commandDone {
			return finish(a, store.StateNothing, "Radarr n'a trouvé aucune release qu'il considère comme une amélioration")
		}
		a.State = store.StateSearching
	case !grabbed && a.DownloadID == "":
		if o.silence > unconfirmedLimit {
			return finish(a, store.StateLost, "Radarr n'a pas confirmé la demande, vérifier dans Radarr avant de recommencer")
		}
		a.State = store.StateWaiting
	case o.silence > vanishedLimit:
		return finish(a, store.StateLost, "absent de la file et de l'historique, vérifier dans Radarr")
	case a.State == store.StateSending || a.State == store.StateSearching:
		a.State, a.Message = store.StateWaiting, ""
	}
	// Otherwise the state is kept: an item leaves the queue shortly before its
	// final event is recorded.
	return a
}

func finish(a store.Action, state store.ActionState, message string) store.Action {
	a.State, a.Message = state, message
	if state == store.StateImported {
		a.Progress = 1
	}
	return a
}

func inQueue(a store.Action, item radarr.QueueItem) store.Action {
	a.Release = cmp.Or(a.Release, item.Title)
	a.DownloadID = cmp.Or(a.DownloadID, item.DownloadID)
	if item.Size > 0 {
		a.Progress = min(max(1-item.SizeLeft/item.Size, 0), 1)
	}
	a.Message = queueMessage(item)
	switch item.TrackedDownloadState {
	case "importBlocked":
		a.State = store.StateImportBlocked
	case "failedPending", "failed": // the final event follows
		a.State = store.StateFailedPending
	case "importPending", "importing", "imported":
		a.State = store.StateImporting
	default:
		a.State = store.StateDownloading
		if item.Status == "delay" {
			a.State = store.StateWaiting
			a.Message = cmp.Or(a.Message, "en attente, selon le profil de délai de Radarr")
		}
	}
	return a
}

func queueMessage(item radarr.QueueItem) string {
	var out []string
	add := func(m radarr.Message) {
		if text := strings.TrimSpace(string(m)); text != "" && !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	add(item.ErrorMessage)
	for _, status := range item.StatusMessages {
		if len(status.Messages) == 0 {
			add(status.Title)
		}
		for _, m := range status.Messages {
			add(m)
		}
	}
	return strings.Join(out, " ; ")
}
