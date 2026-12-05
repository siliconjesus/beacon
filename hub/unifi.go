package main

// Optional UniFi collector: polls a UniFi Network controller (UDM, UDM Pro, Cloud Key)
// through its read-only API and keeps the latest snapshot in memory for the
// "UniFi statistics" tab. Only GET requests are sent. Only the fields shown on
// the page are kept; Wi-Fi passphrases and other secrets in the API responses are
// never stored or rendered.
//
//	UNIFI_URL=https://192.0.2.1  UNIFI_API_KEY=...  [UNIFI_SITE=default]  [UNIFI_VERIFY_TLS=1]

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type UniFi struct {
	base, site, key string
	interval        time.Duration
	client          *http.Client

	mu   sync.RWMutex
	snap *NetSnapshot
	err  error
	last time.Time // time of the last attempt
}

// NewUniFiFromEnv returns nil when UNIFI_URL or UNIFI_API_KEY is unset (feature off).
func NewUniFiFromEnv(interval time.Duration) *UniFi {
	base := strings.TrimRight(os.Getenv("UNIFI_URL"), "/")
	key := os.Getenv("UNIFI_API_KEY")
	if base == "" || key == "" {
		return nil
	}
	if !strings.HasPrefix(base, "http") {
		base = "https://" + base
	}
	site := os.Getenv("UNIFI_SITE")
	if site == "" {
		site = "default"
	}
	verify := os.Getenv("UNIFI_VERIFY_TLS") == "1"
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: !verify}, // UniFi consoles ship a self-signed cert
		DialContext:     (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	}
	return &UniFi{base: base, site: site, key: key, interval: interval,
		client: &http.Client{Transport: tr, Timeout: 30 * time.Second}}
}

func (u *UniFi) Run() {
	log.Printf("unifi: polling %s (site %s) every %s", u.base, u.site, u.interval)
	for {
		u.Poll()
		time.Sleep(u.interval)
	}
}

func (u *UniFi) Poll() {
	snap, err := u.fetch()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.last = time.Now()
	u.err = err
	if err != nil {
		log.Printf("unifi: %v", err)
		return
	}
	u.snap = snap
}

// State returns the latest good snapshot (may be nil), the last error and attempt time.
func (u *UniFi) State() (*NetSnapshot, error, time.Time) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.snap, u.err, u.last
}

type obj = map[string]any

func (u *UniFi) get(path string) ([]obj, error) {
	req, err := http.NewRequest("GET", u.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-KEY", u.key)
	req.Header.Set("Accept", "application/json")
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return decodeList(body)
}

// decodeList accepts the classic API's {"meta":…,"data":[…]} and the v2 API's bare arrays.
func decodeList(body []byte) ([]obj, error) {
	var list []obj
	if err := json.Unmarshal(body, &list); err == nil {
		return list, nil
	}
	var wrap struct {
		Data []obj `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, err
	}
	return wrap.Data, nil
}

func (u *UniFi) fetch() (*NetSnapshot, error) {
	classic := "/proxy/network/api/s/" + u.site + "/"
	v2 := "/proxy/network/v2/api/site/" + u.site + "/"
	paths := map[string]string{
		"user": classic + "rest/user", "sta": classic + "stat/sta", "device": classic + "stat/device",
		"net": classic + "rest/networkconf", "wlan": classic + "rest/wlanconf", "pf": classic + "rest/portforward",
		"zone": v2 + "firewall/zone", "policy": v2 + "firewall-policies", "dns": v2 + "static-dns",
	}
	raw := map[string][]obj{}
	for name, p := range paths {
		list, err := u.get(p)
		if err != nil {
			if name == "user" || name == "device" { // the page is useless without these
				return nil, err
			}
			log.Printf("unifi: skipping %s", err)
		}
		raw[name] = list
	}
	return BuildSnapshot(raw, time.Now()), nil
}

// ---- view model

type NetSnapshot struct {
	Taken     time.Time
	Clients   []NetClient
	Connected int
	Recent    int // seen in the last hour (by last_seen)
	Devices   []NetDevice
	DevicesUp int
	Networks  []NetNetwork
	WLANs     []NetWLAN
	Zones     []NetZone
	Policies  []NetPolicy
	Custom    int
	Forwards  []NetForward
	ForwardOn int
	DNS       []NetDNS
}

type NetClient struct {
	Name, Hostname, IP, IPKey, Network, Link, Uplink, Vendor, MAC string
	Fixed, Blocked, Guest, Connected                              bool
	Signal                                                        int
	FirstSeen, LastSeen                                           time.Time
}

type NetDevice struct {
	Name, Model, Type, IP, Version, Upgrade, MAC string
	Up                                           bool
	Uptime                                       int64
	DownSince                                    time.Time
}

type NetNetwork struct {
	Name, Purpose, Subnet, DHCP, Domain, DNS, Zone string
	VLAN                                           int
	Enabled                                        bool
}

type NetWLAN struct {
	Name, Security, Mode, Network   string
	Enabled, Guest, Hidden, Isolate bool
}

type NetZone struct {
	Name, Networks string
	BuiltIn        bool
}

type NetPolicy struct {
	Name, Action, Source, Dest, Proto string
	Enabled, BuiltIn                  bool
	Hits                              int64
	LastHit                           time.Time
}

type NetForward struct {
	Name, WANPort, To, Port, Proto, WAN string
	Enabled, Limited                    bool
}

type NetDNS struct {
	Name, Type, Value string
	Enabled           bool
}

func jstr(m obj, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func jnum(m obj, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case string:
		i, _ := strconv.ParseInt(v, 10, 64)
		return i
	}
	return 0
}

func jbool(m obj, k string, def bool) bool {
	if v, ok := m[k].(bool); ok {
		return v
	}
	return def
}

func strs(m obj, k string) []string {
	arr, _ := m[k].([]any)
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

func unix(sec int64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// ipKey makes IPv4 addresses sort numerically as text.
func ipKey(ip string) string {
	p := strings.Split(ip, ".")
	if len(p) != 4 {
		return ip
	}
	for i := range p {
		v, _ := strconv.Atoi(p[i])
		p[i] = fmt.Sprintf("%03d", v)
	}
	return strings.Join(p, ".")
}

func BuildSnapshot(raw map[string][]obj, now time.Time) *NetSnapshot {
	snap := &NetSnapshot{Taken: now}
	netName, zoneName := map[string]string{}, map[string]string{}
	for _, x := range raw["net"] {
		netName[jstr(x, "_id")] = jstr(x, "name")
	}
	for _, x := range raw["zone"] {
		zoneName[jstr(x, "_id")] = jstr(x, "name")
	}

	// Clients: known clients (rest/user) merged with what is connected right now (stat/sta).
	sta := map[string]obj{}
	for _, x := range raw["sta"] {
		sta[strings.ToLower(jstr(x, "mac"))] = x
	}
	seen := map[string]bool{}
	addClient := func(x obj, live obj) {
		mac := strings.ToLower(jstr(x, "mac"))
		seen[mac] = true
		c := NetClient{Name: jstr(x, "name"), Hostname: jstr(x, "hostname"), MAC: mac, Vendor: jstr(x, "oui"),
			Fixed: jbool(x, "use_fixedip", false), Blocked: jbool(x, "blocked", false), Guest: jbool(x, "is_guest", false),
			FirstSeen: unix(jnum(x, "first_seen")), LastSeen: unix(jnum(x, "last_seen")), Uplink: jstr(x, "last_uplink_name")}
		c.IP = jstr(x, "last_ip")
		if c.Fixed && jstr(x, "fixed_ip") != "" {
			c.IP = jstr(x, "fixed_ip")
		}
		c.Network = jstr(x, "last_connection_network_name")
		if c.Network == "" {
			c.Network = netName[jstr(x, "network_id")]
		}
		c.Link = "wifi"
		if jbool(x, "is_wired", false) {
			c.Link = "wired"
		} else if r := jstr(x, "last_radio"); r != "" {
			c.Link = r
		}
		if live != nil {
			c.Connected = true
			if ip := jstr(live, "ip"); ip != "" {
				c.IP = ip
			}
			if v := jstr(live, "network"); v != "" {
				c.Network = v
			}
			if jbool(live, "is_wired", false) {
				c.Link = "wired"
			} else if e := jstr(live, "essid"); e != "" {
				c.Link = e
				c.Signal = int(jnum(live, "signal"))
			}
			if ls := jnum(live, "last_seen"); ls > 0 {
				c.LastSeen = unix(ls)
			}
			if c.Hostname == "" {
				c.Hostname = jstr(live, "hostname")
			}
		}
		c.IPKey = ipKey(c.IP)
		snap.Clients = append(snap.Clients, c)
	}
	for _, x := range raw["user"] {
		addClient(x, sta[strings.ToLower(jstr(x, "mac"))])
	}
	for mac, x := range sta { // connected but not in the known-clients list yet
		if !seen[mac] {
			addClient(x, x)
		}
	}
	for _, c := range snap.Clients {
		if c.Connected {
			snap.Connected++
		}
		if !c.LastSeen.IsZero() && now.Sub(c.LastSeen) <= time.Hour {
			snap.Recent++
		}
	}
	sort.SliceStable(snap.Clients, func(i, j int) bool {
		a, c := snap.Clients[i], snap.Clients[j]
		if a.Connected != c.Connected {
			return a.Connected
		}
		return a.LastSeen.After(c.LastSeen)
	})

	for _, x := range raw["device"] {
		d := NetDevice{Name: jstr(x, "name"), Model: jstr(x, "model"), Type: jstr(x, "type"), IP: jstr(x, "ip"),
			Version: jstr(x, "version"), MAC: jstr(x, "mac"), Up: jnum(x, "state") == 1, Uptime: jnum(x, "uptime"),
			DownSince: unix(jnum(x, "disconnected_at"))}
		if jbool(x, "upgradable", false) {
			d.Upgrade = jstr(x, "upgrade_to_firmware")
			if d.Upgrade == "" {
				d.Upgrade = "available"
			}
		}
		if d.Up {
			snap.DevicesUp++
		}
		snap.Devices = append(snap.Devices, d)
	}
	sort.SliceStable(snap.Devices, func(i, j int) bool {
		a, c := snap.Devices[i], snap.Devices[j]
		if a.Up != c.Up {
			return !a.Up
		}
		return a.Type+a.Name < c.Type+c.Name
	})

	for _, x := range raw["net"] {
		nw := NetNetwork{Name: jstr(x, "name"), Purpose: jstr(x, "purpose"), Subnet: jstr(x, "ip_subnet"),
			Domain: jstr(x, "domain_name"), Zone: zoneName[jstr(x, "firewall_zone_id")], Enabled: jbool(x, "enabled", true)}
		if jbool(x, "vlan_enabled", false) {
			nw.VLAN = int(jnum(x, "vlan"))
		}
		if jbool(x, "dhcpd_enabled", false) {
			nw.DHCP = jstr(x, "dhcpd_start") + " – " + jstr(x, "dhcpd_stop")
		}
		if jbool(x, "dhcpd_dns_enabled", false) {
			nw.DNS = strings.TrimSpace(jstr(x, "dhcpd_dns_1") + " " + jstr(x, "dhcpd_dns_2"))
		}
		snap.Networks = append(snap.Networks, nw)
	}
	sort.SliceStable(snap.Networks, func(i, j int) bool { return snap.Networks[i].VLAN < snap.Networks[j].VLAN })

	for _, x := range raw["wlan"] {
		mode := jstr(x, "wpa_mode")
		if jbool(x, "wpa3_support", false) {
			if jbool(x, "wpa3_transition", false) {
				mode += "/WPA3 transition"
			} else {
				mode += "/WPA3"
			}
		}
		snap.WLANs = append(snap.WLANs, NetWLAN{Name: jstr(x, "name"), Security: jstr(x, "security"), Mode: mode,
			Network: netName[jstr(x, "networkconf_id")], Enabled: jbool(x, "enabled", true), Guest: jbool(x, "is_guest", false),
			Hidden: jbool(x, "hide_ssid", false), Isolate: jbool(x, "l2_isolation", false)})
	}

	for _, x := range raw["zone"] {
		var names []string
		for _, id := range strs(x, "network_ids") {
			if nm := netName[id]; nm != "" {
				names = append(names, nm)
			} else {
				names = append(names, id[:min(8, len(id))])
			}
		}
		snap.Zones = append(snap.Zones, NetZone{Name: jstr(x, "name"), BuiltIn: jbool(x, "default_zone", false), Networks: strings.Join(names, ", ")})
	}

	side := func(v any) string {
		m, _ := v.(map[string]any)
		if m == nil {
			return ""
		}
		parts := []string{zoneName[jstr(m, "zone_id")]}
		if parts[0] == "" {
			parts[0] = "?"
		}
		for _, k := range []string{"ips", "network_ids", "client_macs"} {
			vals := strs(m, k)
			if k == "network_ids" {
				for i, id := range vals {
					if nm := netName[id]; nm != "" {
						vals[i] = nm
					}
				}
			}
			if len(vals) > 4 {
				vals = append(vals[:4], "…")
			}
			if len(vals) > 0 {
				parts = append(parts, strings.Join(vals, ", "))
			}
		}
		if p := jstr(m, "port"); p != "" {
			parts = append(parts, "port "+p)
		}
		return strings.Join(parts, " · ")
	}
	for _, x := range raw["policy"] {
		p := NetPolicy{Name: jstr(x, "name"), Action: jstr(x, "action"), Proto: jstr(x, "protocol"),
			Source: side(x["source"]), Dest: side(x["destination"]), Enabled: jbool(x, "enabled", true),
			BuiltIn: jbool(x, "predefined", false), Hits: jnum(x, "hits")}
		if ms := jnum(x, "last_hit"); ms > 0 {
			p.LastHit = time.UnixMilli(ms)
		}
		if !p.BuiltIn {
			snap.Custom++
		}
		snap.Policies = append(snap.Policies, p)
	}
	sort.SliceStable(snap.Policies, func(i, j int) bool {
		return !snap.Policies[i].BuiltIn && snap.Policies[j].BuiltIn
	})

	for _, x := range raw["pf"] {
		f := NetForward{Name: jstr(x, "name"), WANPort: jstr(x, "dst_port"), To: jstr(x, "fwd"), Port: jstr(x, "fwd_port"),
			Proto: jstr(x, "proto"), WAN: jstr(x, "pfwd_interface"), Enabled: jbool(x, "enabled", true), Limited: jbool(x, "src_limiting_enabled", false)}
		if f.Enabled {
			snap.ForwardOn++
		}
		snap.Forwards = append(snap.Forwards, f)
	}
	for _, x := range raw["dns"] {
		snap.DNS = append(snap.DNS, NetDNS{Name: jstr(x, "key"), Type: jstr(x, "record_type"), Value: jstr(x, "value"), Enabled: jbool(x, "enabled", true)})
	}
	return snap
}

// ---- page

func (srv *server) networkPage(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"Tab": "unifi", "Title": "UniFi statistics · beacon", "Configured": srv.unifi != nil}
	if srv.unifi != nil {
		snap, err, last := srv.unifi.State()
		data["Snap"], data["Err"], data["Last"], data["Interval"] = snap, err, last, srv.unifi.interval
	}
	srv.render(w, "network.html", data)
}

// POST /network/refresh polls now, at most once a minute, then goes back to the page.
func (srv *server) networkRefresh(w http.ResponseWriter, r *http.Request) {
	if srv.unifi != nil {
		if _, _, last := srv.unifi.State(); time.Since(last) > time.Minute {
			srv.unifi.Poll()
		}
	}
	http.Redirect(w, r, "/network", http.StatusSeeOther)
}
