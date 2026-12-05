package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Made-up data in the shapes the UniFi API returns (documentation IPs and MACs only).
func fakeRaw(now time.Time) map[string][]obj {
	ago := func(d time.Duration) float64 { return float64(now.Add(-d).Unix()) }
	return map[string][]obj{
		"net": {{"_id": "n1", "name": "lan", "vlan_enabled": false, "ip_subnet": "192.0.2.1/24", "dhcpd_enabled": true,
			"dhcpd_start": "192.0.2.10", "dhcpd_stop": "192.0.2.200", "firewall_zone_id": "z1"},
			{"_id": "n2", "name": "iot", "vlan_enabled": true, "vlan": float64(20), "enabled": false, "firewall_zone_id": "z1"}},
		"zone": {{"_id": "z1", "name": "Internal", "default_zone": true, "network_ids": []any{"n1", "n2"}}},
		"user": {
			{"mac": "00:00:5E:00:53:01", "name": "desk", "last_ip": "192.0.2.50", "is_wired": true, "last_seen": ago(2 * time.Hour), "network_id": "n1"},
			{"mac": "00:00:5e:00:53:02", "hostname": "laptop", "last_ip": "192.0.2.9", "fixed_ip": "192.0.2.5", "use_fixedip": true,
				"last_seen": ago(3 * 24 * time.Hour), "first_seen": ago(400 * 24 * time.Hour)},
		},
		"sta": {
			{"mac": "00:00:5e:00:53:01", "ip": "192.0.2.51", "is_wired": true, "last_seen": ago(time.Minute)},
			{"mac": "00:00:5e:00:53:03", "hostname": "phone", "ip": "192.0.2.77", "essid": "home", "signal": float64(-60), "last_seen": ago(time.Minute)},
		},
		"device": {
			{"name": "gw", "model": "UDMPRO", "type": "udm", "state": float64(1), "uptime": float64(90000)},
			{"name": "ap-garage", "model": "U6P", "type": "uap", "state": float64(0), "upgradable": true, "upgrade_to_firmware": "9.9.9"},
		},
		"wlan": {{"name": "home", "wpa_mode": "wpa2", "wpa3_support": true, "wpa3_transition": true, "networkconf_id": "n1",
			"x_passphrase": "must-not-leak"}},
		"policy": {
			{"name": "Allow All", "action": "ALLOW", "predefined": true, "hits": float64(1234567),
				"source": map[string]any{"zone_id": "z1"}, "destination": map[string]any{"zone_id": "z1"}},
			{"name": "Block iot", "action": "BLOCK", "enabled": true, "last_hit": float64(now.UnixMilli()),
				"source": map[string]any{"zone_id": "z1", "network_ids": []any{"n2"}}, "destination": map[string]any{"zone_id": "zx", "port": "443"}},
		},
		"pf":  {{"name": "game", "dst_port": "25565", "fwd": "192.0.2.50", "fwd_port": "25565", "enabled": false}},
		"dns": {{"key": "nas.example", "record_type": "A", "value": "192.0.2.60"}},
	}
}

func TestBuildSnapshot(t *testing.T) {
	now := time.Now()
	s := BuildSnapshot(fakeRaw(now), now)

	if len(s.Clients) != 3 || s.Connected != 2 {
		t.Fatalf("clients=%d connected=%d, want 3 and 2", len(s.Clients), s.Connected)
	}
	if s.Recent != 2 {
		t.Errorf("recent=%d, want 2", s.Recent)
	}
	if !s.Clients[0].Connected || !s.Clients[1].Connected || s.Clients[2].Connected {
		t.Errorf("connected clients should sort first: %+v", s.Clients)
	}
	byMAC := map[string]NetClient{}
	for _, c := range s.Clients {
		byMAC[c.MAC] = c
	}
	if c := byMAC["00:00:5e:00:53:01"]; c.IP != "192.0.2.51" || c.Network != "lan" || c.Link != "wired" {
		t.Errorf("desk: live IP and known network expected, got %+v", c)
	}
	if c := byMAC["00:00:5e:00:53:02"]; c.IP != "192.0.2.5" || !c.Fixed || c.IPKey != "192.000.002.005" {
		t.Errorf("laptop: fixed IP expected, got %+v", c)
	}
	if c := byMAC["00:00:5e:00:53:03"]; c.Hostname != "phone" || c.Link != "home" || c.Signal != -60 {
		t.Errorf("phone: connected-only client expected, got %+v", c)
	}

	if s.DevicesUp != 1 || s.Devices[0].Name != "ap-garage" || s.Devices[0].Upgrade != "9.9.9" {
		t.Errorf("offline device should sort first with its upgrade: %+v", s.Devices)
	}
	if s.Networks[0].Name != "lan" || s.Networks[1].VLAN != 20 || s.Networks[1].Enabled {
		t.Errorf("networks: %+v", s.Networks)
	}
	if s.WLANs[0].Mode != "wpa2/WPA3 transition" || s.WLANs[0].Network != "lan" {
		t.Errorf("wlan: %+v", s.WLANs[0])
	}
	if s.Zones[0].Networks != "lan, iot" {
		t.Errorf("zone networks: %q", s.Zones[0].Networks)
	}
	if s.Custom != 1 || s.Policies[0].Name != "Block iot" {
		t.Errorf("custom policies should sort first: %+v", s.Policies)
	}
	if p := s.Policies[0]; p.Source != "Internal · iot" || p.Dest != "? · port 443" || p.LastHit.IsZero() {
		t.Errorf("policy sides: %+v", p)
	}
	if s.ForwardOn != 0 || len(s.Forwards) != 1 || len(s.DNS) != 1 {
		t.Errorf("forwards/dns: %+v %+v", s.Forwards, s.DNS)
	}
}

func TestDecodeList(t *testing.T) {
	for _, body := range []string{`{"meta":{"rc":"ok"},"data":[{"a":1},{"a":2}]}`, `[{"a":1},{"a":2}]`} {
		l, err := decodeList([]byte(body))
		if err != nil || len(l) != 2 {
			t.Errorf("%s: %v %v", body, l, err)
		}
	}
}

func TestNetworkPage(t *testing.T) {
	ui, err := NewUI(webFS, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	srv := &server{ui: ui}

	w := httptest.NewRecorder()
	srv.networkPage(w, httptest.NewRequest("GET", "/network", nil))
	if !strings.Contains(w.Body.String(), "UniFi statistics are off") {
		t.Errorf("unconfigured page should explain setup")
	}

	srv.unifi = &UniFi{interval: 30 * time.Minute, snap: BuildSnapshot(fakeRaw(now), now), last: now}
	w = httptest.NewRecorder()
	srv.networkPage(w, httptest.NewRequest("GET", "/network", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{`class="active">UniFi statistics`, "ap-garage", "192.0.2.51", "1,234,567", "wpa2/WPA3 transition", "nas.example"} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(body, "must-not-leak") {
		t.Error("Wi-Fi passphrase leaked into the page")
	}
}
