// beacon-hub receives check-ins from beacon.sh / beacon.ps1 and serves a dashboard.
//
//	BEACON_TOKEN=secret beacon-hub -listen :8080 -db beacon.db
package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"flag"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // so TZ=Area/City works in minimal images
)

//go:embed web/templates/*.html web/static/*
var webFS embed.FS

type server struct {
	store *Store
	token string
	stale time.Duration
	ui    *UI
	unifi *UniFi // nil when UNIFI_URL / UNIFI_API_KEY are unset
}

func main() {
	listen := flag.String("listen", ":8080", "address to listen on")
	dbPath := flag.String("db", "beacon.db", "SQLite database file")
	stale := flag.Duration("stale", 15*time.Minute, "mark a host offline after this long without a check-in")
	keep := flag.Duration("keep", 14*24*time.Hour, "how long to keep history")
	forget := flag.String("forget", "", "delete a host and its history, then exit")
	unifiEvery := flag.Duration("unifi-interval", 30*time.Minute, "how often to poll the UniFi console (when UNIFI_URL is set)")
	flag.Parse()

	store, err := OpenStore(*dbPath)
	if err != nil {
		log.Fatalf("open %s: %v", *dbPath, err)
	}
	if *forget != "" {
		if err := store.Forget(cleanHost(*forget)); err != nil {
			log.Fatal(err)
		}
		log.Printf("forgot %s", *forget)
		return
	}

	token := os.Getenv("BEACON_TOKEN")
	if token == "" {
		log.Print("WARNING: BEACON_TOKEN is not set; accepting check-ins from anyone")
	}
	ui, err := NewUI(webFS, *stale)
	if err != nil {
		log.Fatal(err)
	}
	s := &server{store: store, token: token, stale: *stale, ui: ui, unifi: NewUniFiFromEnv(*unifiEvery)}
	if s.unifi != nil {
		go s.unifi.Run()
	}

	go func() {
		for {
			if n, err := store.Prune(*keep); err != nil {
				log.Printf("prune: %v", err)
			} else if n > 0 {
				log.Printf("pruned %d old history rows", n)
			}
			time.Sleep(time.Hour)
		}
	}()

	static, _ := fs.Sub(webFS, "web/static")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/checkin", s.checkin)
	mux.HandleFunc("GET /api/hosts", s.apiHosts)
	mux.HandleFunc("GET /api/hosts/{name}", s.apiHost)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /partials/hosts", s.partialHosts)
	mux.HandleFunc("GET /host/{name}", s.hostPage)
	mux.HandleFunc("GET /partials/host/{name}", s.partialHost)
	mux.HandleFunc("GET /network", s.networkPage)
	mux.HandleFunc("POST /network/refresh", s.networkRefresh)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		http.ServeFileFS(w, r, static, "favicon.svg")
	})

	srv := &http.Server{Addr: *listen, Handler: logRequests(mux), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("beacon-hub listening on %s (db %s, offline after %s)", *listen, *dbPath, *stale)
	log.Fatal(srv.ListenAndServe())
}

func (s *server) checkin(w http.ResponseWriter, r *http.Request) {
	if s.token != "" {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	c := ParseCheckin(string(body))
	if c.Host == "" {
		http.Error(w, "missing host=", http.StatusBadRequest)
		return
	}
	c.Received = time.Now()
	c.Addr, _, _ = net.SplitHostPort(r.RemoteAddr)
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" { // behind an OpenShift route / proxy
		c.Addr = strings.TrimSpace(strings.Split(xf, ",")[0])
	}
	if err := s.store.Save(c); err != nil {
		log.Printf("save %s: %v", c.Host, err)
		http.Error(w, "store error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiHosts(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.store.Hosts()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	type out struct {
		Checkin
		Status   string    `json:"status"`
		LastSeen time.Time `json:"last_seen"`
	}
	list := []out{}
	for _, h := range hosts {
		list = append(list, out{Checkin: h.Latest, Status: s.ui.status(h), LastSeen: h.LastSeen})
	}
	writeJSON(w, list)
}

func (s *server) apiHost(w http.ResponseWriter, r *http.Request) {
	h, ok, err := s.store.Host(cleanHost(r.PathValue("name")))
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	hist, _ := s.store.History(h.Name, time.Now().Add(-24*time.Hour))
	writeJSON(w, map[string]any{"host": h.Latest, "status": s.ui.status(h), "last_seen": h.LastSeen, "history_24h": hist})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/partials/") && !strings.HasPrefix(r.URL.Path, "/static/") && r.URL.Path != "/favicon.ico" {
			log.Printf("%s %s %s %s", r.RemoteAddr, r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}
