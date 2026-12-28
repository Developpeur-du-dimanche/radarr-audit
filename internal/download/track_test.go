package download

import (
	"testing"
	"time"

	"radarr-audit/internal/radarr"
	"radarr-audit/internal/store"
)

func event(id int, kind, title, downloadID string, data ...string) radarr.HistoryRecord {
	e := radarr.HistoryRecord{ID: id, EventType: kind, SourceTitle: title, DownloadID: downloadID, Data: radarr.HistoryData{}}
	for i := 0; i+1 < len(data); i += 2 {
		e.Data[data[i]] = data[i+1]
	}
	return e
}

func queued(title, downloadID, state string) radarr.QueueItem {
	return radarr.QueueItem{Title: title, DownloadID: downloadID, Status: "downloading", TrackedDownloadState: state, Size: 100, SizeLeft: 25}
}

func TestAdvance(t *testing.T) {
	grab := store.Action{Kind: store.ActionGrab, State: store.StateWaiting, Release: "Film-A", LastHistoryID: 10}
	auto := store.Action{Kind: store.ActionAutoSearch, State: store.StateSearching, CommandID: 1, LastHistoryID: 10}
	followed := grab
	followed.DownloadID, followed.State = "HASH", store.StateDownloading
	grabbed := event(11, "grabbed", "Film-A", "HASH", "size", "42", "indexer", "T")

	tests := map[string]struct {
		action  store.Action
		seen    observation
		want    store.ActionState
		message string
	}{
		"nothing yet":        {grab, observation{silence: time.Minute}, store.StateWaiting, ""},
		"grab never seen":    {grab, observation{silence: 6 * time.Minute}, store.StateLost, "Radarr n'a pas confirmé la demande, vérifier dans Radarr avant de recommencer"},
		"grabbed":            {grab, observation{events: []radarr.HistoryRecord{grabbed}, silence: 6 * time.Minute}, store.StateWaiting, ""},
		"old events ignored": {grab, observation{events: []radarr.HistoryRecord{event(9, "grabbed", "Film-A", "OLD"), event(10, "downloadFolderImported", "Film-A", "OLD")}}, store.StateWaiting, ""},
		"another release grabbed meanwhile": {grab, observation{events: []radarr.HistoryRecord{
			event(11, "grabbed", "Film-B", "OTHER"), event(12, "downloadFolderImported", "Film-B", "OTHER")}}, store.StateWaiting, ""},
		"downloading":       {followed, observation{queue: []radarr.QueueItem{queued("x", "hash", "downloading")}}, store.StateDownloading, ""},
		"import pending":    {followed, observation{queue: []radarr.QueueItem{queued("x", "HASH", "importPending")}}, store.StateImporting, ""},
		"leaving the queue": {followed, observation{silence: time.Minute}, store.StateDownloading, ""},
		"vanished":          {followed, observation{silence: 31 * time.Minute}, store.StateLost, "absent de la file et de l'historique, vérifier dans Radarr"},
		"import wins over the queue": {followed, observation{queue: []radarr.QueueItem{queued("x", "HASH", "importing")},
			events: []radarr.HistoryRecord{event(12, "downloadFolderImported", "file.mkv", "hash")}}, store.StateImported, ""},
		"failed":  {followed, observation{events: []radarr.HistoryRecord{event(12, "downloadFailed", "Film-A", "HASH", "message", "mort")}}, store.StateFailed, "mort"},
		"ignored": {followed, observation{events: []radarr.HistoryRecord{event(12, "downloadIgnored", "Film-A", "HASH")}}, store.StateIgnored, "retiré de la file sans import"},
		"blocked": {followed, observation{queue: []radarr.QueueItem{{DownloadID: "HASH", TrackedDownloadState: "importBlocked",
			StatusMessages: []radarr.StatusMessage{{Title: "f", Messages: []radarr.Message{"Not an upgrade", "Not an upgrade"}}, {Title: "Sample"}}}}},
			store.StateImportBlocked, "Not an upgrade ; Sample"},
		"failure pending": {followed, observation{queue: []radarr.QueueItem{{DownloadID: "HASH", TrackedDownloadState: "failedPending", ErrorMessage: "erreur"}}},
			store.StateFailedPending, "erreur"},
		"search running":  {auto, observation{}, store.StateSearching, ""},
		"search is empty": {auto, observation{commandDone: true}, store.StateNothing, "Radarr n'a trouvé aucune release qu'il considère comme une amélioration"},
		"search grabbed":  {auto, observation{commandDone: true, events: []radarr.HistoryRecord{grabbed}}, store.StateWaiting, ""},
		"search delayed": {auto, observation{commandDone: true, queue: []radarr.QueueItem{{Title: "Film-A", Status: "delay"}}},
			store.StateWaiting, "en attente, selon le profil de délai de Radarr"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := advance(tt.action, tt.seen)
			if got.State != tt.want || got.Message != tt.message {
				t.Errorf("state = %s %q, want %s %q", got.State, got.Message, tt.want, tt.message)
			}
		})
	}

	got := advance(auto, observation{commandDone: true, events: []radarr.HistoryRecord{grabbed}})
	if got.Release != "Film-A" || got.SizeBytes != 42 || got.Indexer != "T" || got.DownloadID != "HASH" {
		t.Errorf("release chosen by Radarr = %+v", got)
	}
	if p := advance(followed, observation{queue: []radarr.QueueItem{queued("x", "HASH", "downloading")}}).Progress; p != 0.75 {
		t.Errorf("progress = %v", p)
	}
}
