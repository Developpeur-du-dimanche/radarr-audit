// Command fake-radarr serves the test fixtures as a Radarr whose downloads are
// simulated, for local development without a real instance.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"radarr-audit/internal/radarrtest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:7879", "adresse d'écoute")
	dir := flag.String("fixtures", "testdata/radarr", "dossier des fixtures")
	step := flag.Duration("step", 6*time.Second, "durée d'une étape de téléchargement simulé")
	delay := flag.Duration("search-delay", 3*time.Second, "durée d'une recherche interactive")
	flag.Parse()

	fake, err := radarrtest.New(*dir)
	if err != nil {
		log.Fatal(err)
	}
	fake.SearchDelay = *delay
	go func() {
		for range time.Tick(*step) {
			fake.Step()
		}
	}()
	fmt.Printf("Faux Radarr sur http://%s (clé API : %s)\n", *addr, radarrtest.APIKey)
	srv := &http.Server{Addr: *addr, ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %q", r.Method, r.URL.RequestURI()) // #nosec G706 -- quoted, development tool
			fake.ServeHTTP(w, r)
		})}
	log.Fatal(srv.ListenAndServe())
}
