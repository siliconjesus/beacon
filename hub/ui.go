package main

import (
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// UI renders the dashboard pages and the htmx partials they poll.
type UI struct {
	tmpl  *template.Template
	stale time.Duration
}

func NewUI(files fs.FS, stale time.Duration) (*UI, error) {
	u := &UI{stale: stale}
	funcs := template.FuncMap{
		"ago":       ago,
		"bytesKB":   bytesKB,
		"level":     level,
		"pct0":      func(f float64) int { return int(f + 0.5) },
		"dur":       durSecs,
		"spark":     spark,
		"hasPrefix": strings.HasPrefix,
		"float":     func(i int) float64 { return float64(i) },
		"years":     func(h int) string { return fmt.Sprintf("%.1f", float64(h)/8766) },
		"dict":      dict,
		"agoT":      agoT,
		"stamp":     func(t time.Time) string { return t.Format("2006-01-02 15:04") },
		"uptime":    func(s int64) string { return durSecs(fmt.Sprint(s)) },
		"unix":      func(t time.Time) int64 { return t.Unix() },
		"comma":     comma,
	}
	t, err := template.New("").Funcs(funcs).ParseFS(files, "web/templates/*.html")
	if err != nil {
		return nil, err
	}
	u.tmpl = t
	return u, nil
}

// staleFor is how long a host may stay quiet before it shows as offline: the hub's
// -stale, or three of the host's own check-in intervals if it reports a longer one.
func (u *UI) staleFor(h HostRow) time.Duration {
	if m := h.Latest.Num("interval_min"); m > 0 {
		if d := time.Duration(3*m) * time.Minute; d > u.stale {
			return d
		}
	}
	return u.stale
}

// status: offline (no check-in within staleFor), warn (has warnings), ok.
func (u *UI) status(h HostRow) string {
	switch {
	case time.Since(h.LastSeen) > u.staleFor(h):
		return "offline"
	case len(h.Latest.Warnings) > 0:
		return "warn"
	}
	return "ok"
}

type card struct {
	HostRow
	Status   string
	CPU      float64
	Mem      float64
	Disk     Disk
	HasDisk  bool
	DiskPct  float64
	GPUUtil  int
	GPUTemp  int
	Warnings int
}

func (u *UI) cards(store *Store) ([]card, map[string]int, error) {
	hosts, err := store.Hosts()
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]int{}
	var out []card
	for _, h := range hosts {
		c := card{HostRow: h, Status: u.status(h), CPU: h.Latest.CPUPct(), Mem: h.Latest.MemPct(), Warnings: len(h.Latest.Warnings)}
		c.Disk, c.HasDisk = h.Latest.DiskMax()
		c.DiskPct = float64(c.Disk.Pct)
		c.GPUUtil, c.GPUTemp = h.Latest.GPUMax()
		counts[c.Status]++
		out = append(out, c)
	}
	rank := map[string]int{"offline": 0, "warn": 1, "ok": 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Status] < rank[out[j].Status] })
	return out, counts, nil
}

func (s *server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.ui.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

func (s *server) page(w http.ResponseWriter, r *http.Request) {
	cards, counts, err := s.ui.cards(s.store)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "index.html", map[string]any{"Cards": cards, "Counts": counts, "Stale": s.stale})
}

func (s *server) partialHosts(w http.ResponseWriter, r *http.Request) {
	cards, counts, err := s.ui.cards(s.store)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "grid", map[string]any{"Cards": cards, "Counts": counts, "Stale": s.stale})
}

func (s *server) hostData(name string) (map[string]any, bool) {
	h, ok, err := s.store.Host(cleanHost(name))
	if err != nil || !ok {
		return nil, false
	}
	hist, _ := s.store.History(h.Name, time.Now().Add(-24*time.Hour))
	keys := make([]string, 0, len(h.Latest.Fields))
	for k := range h.Latest.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return map[string]any{
		"H": h, "Status": s.ui.status(h), "Keys": keys, "Hist": hist,
		"CPU": h.Latest.CPUPct(), "Mem": h.Latest.MemPct(), "MemTotalKB": int64(h.Latest.Num("mem_total_kb")),
	}, true
}

func (s *server) hostPage(w http.ResponseWriter, r *http.Request) {
	d, ok := s.hostData(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.render(w, "host.html", d)
}

func (s *server) partialHost(w http.ResponseWriter, r *http.Request) {
	d, ok := s.hostData(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.render(w, "hostbody", d)
}

// ---- template helpers

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func durSecs(s string) string {
	var n int64
	fmt.Sscan(s, &n)
	if n <= 0 {
		return "?"
	}
	d := time.Duration(n) * time.Second
	if d >= 48*time.Hour {
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

func bytesKB(kb int64) string {
	f := float64(kb)
	for _, unit := range []string{"KB", "MB", "GB", "TB"} {
		if f < 1024 || unit == "TB" {
			if f < 10 {
				return fmt.Sprintf("%.1f %s", f, unit)
			}
			return fmt.Sprintf("%.0f %s", f, unit)
		}
		f /= 1024
	}
	return ""
}

// level maps a percent to a CSS class for bars.
func level(p float64) string {
	switch {
	case p >= 90:
		return "bad"
	case p >= 75:
		return "mid"
	}
	return "good"
}

// spark draws a small inline SVG line for one metric from the history.
func spark(points []Point, metric string) template.HTML {
	const w, h = 240.0, 40.0
	var vals []float64
	for _, p := range points {
		v := map[string]float64{"cpu": p.CPU, "mem": p.Mem, "disk": p.Disk, "gpu": p.GPUUtil, "gputemp": p.GPUTemp}[metric]
		if v >= 0 {
			vals = append(vals, v)
		}
	}
	if len(vals) < 2 {
		return template.HTML(`<span class="muted">not enough data yet</span>`)
	}
	top := 100.0
	if metric == "gputemp" {
		top = 100
	}
	var b strings.Builder
	for i, v := range vals {
		x := float64(i) * w / float64(len(vals)-1)
		y := h - (min(v, top)/top)*h
		fmt.Fprintf(&b, "%.1f,%.1f ", x, y)
	}
	return template.HTML(fmt.Sprintf(
		`<svg class="spark" viewBox="0 0 %.0f %.0f" preserveAspectRatio="none" role="img" aria-label="%s, last 24 hours"><polyline points="%s"/></svg>`,
		w, h, metric, b.String()))
}

// dict builds a map from key/value pairs, for passing several values to a template.
func dict(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[fmt.Sprint(kv[i])] = kv[i+1]
	}
	return m
}

// agoT is ago for times that may be unset.
func agoT(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return ago(t)
}

// comma formats 1234567 as 1,234,567.
func comma(n int64) string {
	str := fmt.Sprint(n)
	if n < 0 {
		return "-" + comma(-n)
	}
	for i := len(str) - 3; i > 0; i -= 3 {
		str = str[:i] + "," + str[i:]
	}
	return str
}
