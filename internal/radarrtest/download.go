package radarrtest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file simulates the part of Radarr that writes. Time only moves with
// Step, so that tests control every stage.

type download struct {
	id      string
	movieID int
	release object
	stage   int
}

type command struct {
	id, movieID int
	status      string
}

type simulation struct {
	releases  map[string]object // cached results, by guid
	downloads []*download
	commands  []*command
	lastID    int
}

func (s *Server) routeDownloads() {
	s.sim.releases = map[string]object{}
	s.mux.HandleFunc("GET /api/v3/movie/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		s.mu.Lock()
		movie := s.find("movie", "id", id)
		s.mu.Unlock()
		if movie == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, movie)
	})
	s.mux.HandleFunc("GET /api/v3/history/movie", s.list("history", func(r *http.Request, o object) bool {
		return r.URL.Query().Get("movieId") == strconv.Itoa(number(o["movieId"]))
	}))
	s.mux.HandleFunc("GET /api/v3/release", s.searchReleases)
	s.mux.HandleFunc("POST /api/v3/release", s.grabRelease)
	s.mux.HandleFunc("GET /api/v3/queue", s.getQueue)
	s.mux.HandleFunc("POST /api/v3/command", s.startCommand)
	s.mux.HandleFunc("GET /api/v3/command/{id}", s.getCommand)
}

// find returns the first fixture whose field has this value. s.mu is held.
func (s *Server) find(fixture, field string, value int) object {
	for _, o := range s.fixtures[fixture] {
		if number(o[field]) == value {
			return o
		}
	}
	return nil
}

var plain = strings.NewReplacer(" ", ".", "é", "e", "è", "e", "ê", "e", "É", "E", "à", "a", "ô", "o", "'", ".")

// makeReleases covers every case of the interface. The suffix decides what
// happens after the grab.
func makeReleases(movie object) []object {
	id, title := number(movie["id"]), plain.Replace(fmt.Sprint(movie["title"]))
	bluray := func(id, lines int) object {
		return object{"id": id, "name": fmt.Sprintf("Bluray-%dp", lines), "source": "bluray", "resolution": lines, "modifier": "none"}
	}
	web := object{"id": 3, "name": "WEBDL-1080p", "source": "webdl", "resolution": 1080, "modifier": "none"}
	french, english := object{"id": 2, "name": "French"}, object{"id": 1, "name": "English"}
	var out []object
	add := func(name string, quality object, gigabytes float64, score int, languages []object, rejections ...string) object {
		n := len(out) + 1
		secret := fmt.Sprintf("https://tracker.invalid/t/%d-%d?passkey=FAKEPASSKEY", id, n)
		rel := object{
			"guid": secret, "downloadUrl": secret, "magnetUrl": "magnet:?tr=" + secret, "infoUrl": secret,
			"indexerId": 1, "indexer": "Tracker A", "title": title + "." + strconv.Itoa(number(movie["year"])) + "." + name,
			"quality":           object{"quality": quality, "revision": object{"version": 1, "real": 0, "isRepack": false}},
			"customFormatScore": score, "customFormats": []object{}, "languages": languages, "size": int64(gigabytes * 1e9),
			"ageHours": float64(30 * n * n), "seeders": 64 / n, "leechers": n - 1, "protocol": "torrent",
			"rejected": len(rejections) > 0, "rejections": append([]string{}, rejections...),
			"mappedMovieId": id, "downloadAllowed": true,
		}
		out = append(out, rel)
		return rel
	}
	add("MULTi.VFF.1080p.BluRay.x265-GOOD", bluray(7, 1080), 8.6, 50, []object{french, english})
	add("MULTi.VFF.1080p.WEB.H264-BLOCKED", web, 7.2, 50, []object{french, english})
	add("MULTi.VFF.1080p.BluRay.x265-HEAVY", bluray(7, 1080), 31, 50, []object{french, english})
	add("MULTi.1080p.WEB.H264-FAIL", web, 6.4, 50, []object{english})
	add("MULTi.VFF.1080p.WEB.H265-NOINDEXER", web, 5.1, 50, []object{french, english})
	add("VOSTFR.1080p.WEB.H264-SUBS", web, 5.9, -1000, []object{english},
		"Custom Formats VOSTFR have score -1000 below Movie's profile minimum 0")
	add("FRENCH.720p.BluRay.x264-SMALL", bluray(6, 720), 3.1, 0, []object{french},
		"Existing file on disk meets cutoff: Bluray-1080p", "Not enough seeders, see https://tracker.invalid/t/7?passkey=FAKEPASSKEY")
	other := add("MULTi.1080p.WEB.H264-OTHER", web, 6.6, 50, []object{french, english}, "Unknown Movie. Unable to identify correct movie using release name.")
	other["title"], other["mappedMovieId"], other["downloadAllowed"] = "Un.Tout.Autre.Film.1999.MULTi.1080p.WEB.H264-OTHER", nil, false
	return out
}

func (s *Server) searchReleases(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.URL.Query().Get("movieId"))
	s.mu.Lock()
	delay := s.SearchDelay
	movie := s.find("movie", "id", id)
	if movie == nil {
		s.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		return
	}
	out := makeReleases(movie)
	for _, rel := range out {
		s.sim.releases[rel["guid"].(string)] = rel
	}
	s.mu.Unlock()
	time.Sleep(delay)
	writeJSON(w, out)
}

func (s *Server) grabRelease(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GUID      string `json:"guid"`
		IndexerID int    `json:"indexerId"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.IndexerID == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rel := s.sim.releases[body.GUID]
	switch {
	case rel == nil || rel["mappedMovieId"] == nil:
		w.WriteHeader(http.StatusNotFound)
	case strings.HasSuffix(rel["title"].(string), "-NOINDEXER"):
		w.WriteHeader(http.StatusConflict)
	default:
		s.grab(rel)
		writeJSON(w, rel)
	}
}

// ForgetReleases empties the cache, as Radarr does after 30 minutes.
func (s *Server) ForgetReleases() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.sim.releases)
}

func (s *Server) nextID() int {
	if s.sim.lastID == 0 {
		s.sim.lastID = 100_000 // above every fixture
	}
	s.sim.lastID++
	return s.sim.lastID
}

func (s *Server) grab(rel object) {
	d := &download{id: fmt.Sprintf("HASH%d", s.nextID()), movieID: number(rel["mappedMovieId"]), release: rel}
	s.sim.downloads = append(s.sim.downloads, d)
	s.record(d, "grabbed", object{"indexer": rel["indexer"], "size": fmt.Sprint(rel["size"]), "guid": rel["guid"],
		"downloadUrl": rel["downloadUrl"], "customFormatScore": fmt.Sprint(rel["customFormatScore"]), "protocol": "2"})
}

func (s *Server) record(d *download, event string, data object) {
	s.fixtures["history"] = append(slices.Clone(s.fixtures["history"]), object{
		"id": s.nextID(), "movieId": d.movieID, "sourceTitle": d.release["title"], "quality": d.release["quality"],
		"languages": d.release["languages"], "date": time.Now().UTC().Format(time.RFC3339), "downloadId": d.id,
		"eventType": event, "data": data,
	})
}

// Step moves every command and download one stage forward:
// grabbed, 40 %, 80 %, import pending, imported.
func (s *Server) Step() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.sim.downloads {
		d.stage++
		title := d.release["title"].(string)
		switch {
		case strings.HasSuffix(title, "-BLOCKED"):
			d.stage = min(d.stage, 3)
		case strings.HasSuffix(title, "-FAIL") && d.stage == 4:
			s.record(d, "downloadFailed", object{"message": "Download failed, tracker https://tracker.invalid/a?passkey=FAKEPASSKEY"})
		case d.stage == 4:
			s.importFile(d)
		}
	}
	s.sim.downloads = slices.DeleteFunc(s.sim.downloads, func(d *download) bool { return d.stage >= 4 })
	for _, c := range s.sim.commands {
		if c.status == "completed" {
			continue
		}
		c.status = "completed"
		movie := s.find("movie", "id", c.movieID)
		file := s.find("moviefile", "movieId", c.movieID)
		// Radarr only takes what its own profile calls an upgrade.
		if movie != nil && (file == nil || file["qualityCutoffNotMet"] == true) {
			s.grab(makeReleases(movie)[0])
		}
	}
}

func (s *Server) importFile(d *download) {
	movie := s.find("movie", "id", d.movieID)
	if movie == nil {
		return
	}
	if old := s.find("moviefile", "movieId", d.movieID); old != nil {
		s.record(d, "movieFileDeleted", object{"reason": "Upgrade", "size": fmt.Sprint(int64(old["size"].(float64)))})
	}
	fileID := s.nextID()
	title, minutes, size := d.release["title"].(string), number(movie["runtime"]), d.release["size"].(int64)
	codec := "h264"
	if strings.Contains(title, "265") {
		codec = "x265"
	}
	audio := []object{{"language": "fre", "codec": "EAC3", "bitrate": 640000, "channels": 5.1, "title": "VFF"},
		{"language": "eng", "codec": "EAC3", "bitrate": 640000, "channels": 5.1, "title": ""}}
	seconds := max(minutes, 90) * 60
	file := object{
		"id": fileID, "movieId": d.movieID, "relativePath": title + ".mkv", "size": float64(size),
		"dateAdded": time.Now().UTC().Format(time.RFC3339), "sceneName": title, "releaseGroup": title[strings.LastIndex(title, "-")+1:],
		"languages": d.release["languages"], "quality": d.release["quality"], "customFormats": []object{},
		"customFormatScore": d.release["customFormatScore"], "qualityCutoffNotMet": false,
		"mediaInfo": object{"videoCodec": codec, "videoBitrate": size*8/int64(seconds) - 1_280_000, "videoBitDepth": 10, "videoFps": 23.976,
			"resolution": "1920x1080", "runTime": fmt.Sprintf("%d:%02d:00", seconds/3600, seconds/60%60), "scanType": "Progressive",
			"audioStreams": audio, "audioLanguages": "fre/eng", "subtitles": "fre"},
	}
	s.fixtures["moviefile"] = append(slices.DeleteFunc(slices.Clone(s.fixtures["moviefile"]), func(o object) bool {
		return number(o["movieId"]) == d.movieID
	}), file)
	updated := maps.Clone(movie) // the old one may be being encoded
	updated["hasFile"], updated["movieFileId"] = true, fileID
	delete(updated, "movieFile")
	movies := slices.Clone(s.fixtures["movie"])
	for i, m := range movies {
		if number(m["id"]) == d.movieID {
			movies[i] = updated
		}
	}
	s.fixtures["movie"] = movies
	s.record(d, "downloadFolderImported", object{"fileId": strconv.Itoa(fileID), "size": strconv.FormatInt(size, 10),
		"customFormatScore": fmt.Sprint(d.release["customFormatScore"])})
}

func (s *Server) getQueue(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	records := []object{}
	for i, d := range s.sim.downloads {
		if d.stage == 0 {
			continue // Radarr takes a while to see a new download
		}
		size := float64(d.release["size"].(int64))
		item := object{"id": i + 1, "movieId": d.movieID, "title": d.release["title"], "downloadId": d.id, "size": size,
			"sizeleft": size * max(0, 1-0.4*float64(d.stage)), "status": "downloading", "trackedDownloadStatus": "ok",
			"trackedDownloadState": "downloading", "statusMessages": []object{}}
		if d.stage == 3 {
			item["sizeleft"], item["status"], item["trackedDownloadState"] = 0, "completed", "importPending"
			switch title := d.release["title"].(string); {
			case strings.HasSuffix(title, "-BLOCKED"):
				item["trackedDownloadState"], item["trackedDownloadStatus"] = "importBlocked", "warning"
				item["statusMessages"] = []object{{"title": title, "messages": []string{"Not an upgrade for existing movie file. Existing quality: Bluray-1080p."}}}
			case strings.HasSuffix(title, "-FAIL"):
				item["trackedDownloadState"], item["status"] = "failedPending", "failed"
				item["errorMessage"] = "Torrent en erreur sur https://tracker.invalid/a?passkey=FAKEPASSKEY"
			}
		}
		records = append(records, item)
	}
	s.mu.Unlock()
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	page, size = max(page, 1), max(size, 1)
	start := min((page-1)*size, len(records))
	writeJSON(w, object{"page": page, "pageSize": size, "totalRecords": len(records), "records": records[start:min(start+size, len(records))]})
}

func (s *Server) startCommand(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		MovieIDs []int  `json:"movieIds"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Name != "MoviesSearch" || len(body.MovieIDs) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &command{id: s.nextID(), movieID: body.MovieIDs[0], status: "started"}
	s.sim.commands = append(s.sim.commands, c)
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, object{"id": c.id, "name": body.Name, "status": c.status})
}

func (s *Server) getCommand(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.sim.commands {
		if c.id == id {
			writeJSON(w, object{"id": c.id, "name": "MoviesSearch", "status": c.status})
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}
