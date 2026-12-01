package main

import (
	"testing"
	"time"
)

func TestParseCheckin(t *testing.T) {
	body := `agent_version=1
host=Gamebox.local
os=Linux
cpu_pct=37
mem_total_kb=32000000
mem_used_kb=8000000
disk=/|100000|91000|91
disk=/home|200000|20000|10
disk=broken
gpu=0|NVIDIA GeForce RTX 5060|12|900|8151|61
gpu=1|NVIDIA GeForce RTX 3060 Ti|88|7000|8192|79.62
warn=disk: / is 91% full
smart=Samsung_970|Samsung SSD 970 EVO 500GB|ok|37|28205|
smart=Old_SATA|Old SATA 500GB|warn|40|50000|bad sectors 12
smart=broken
no equals sign here
=empty key
`
	c := ParseCheckin(body)
	if c.Host != "gamebox.local" {
		t.Errorf("host = %q", c.Host)
	}
	if len(c.Disks) != 2 || c.Disks[0].Pct != 91 {
		t.Errorf("disks = %+v", c.Disks)
	}
	if d, _ := c.DiskMax(); d.Mount != "/" {
		t.Errorf("fullest disk = %+v", d)
	}
	if len(c.GPUs) != 2 || c.GPUs[1].TempC != 79 {
		t.Errorf("gpus = %+v", c.GPUs)
	}
	if u, temp := c.GPUMax(); u != 88 || temp != 79 {
		t.Errorf("gpu max = %d %d", u, temp)
	}
	if len(c.Drives) != 2 || c.Drives[1].Status != "warn" || c.Drives[1].Detail != "bad sectors 12" || c.Drives[0].PowerOnHours != 28205 {
		t.Errorf("drives = %+v", c.Drives)
	}
	if len(c.Warnings) != 1 {
		t.Errorf("warnings = %v", c.Warnings)
	}
	if c.MemPct() != 25 {
		t.Errorf("mem pct = %v", c.MemPct())
	}
	if c.CPUPct() != 37 {
		t.Errorf("cpu pct = %v", c.CPUPct())
	}
}

func TestCleanHost(t *testing.T) {
	for in, want := range map[string]string{
		"MacBookPro":       "macbookpro",
		"bad name/../x":    "bad-name-..-x",
		"  ultra1  ":       "ultra1",
		"":                 "",
		"<script>alert(1)": "script-alert-1",
	} {
		if got := cleanHost(in); got != want {
			t.Errorf("cleanHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMissingCPU(t *testing.T) {
	c := ParseCheckin("host=x\n")
	if c.CPUPct() != -1 || c.MemPct() != -1 {
		t.Errorf("unknown metrics should be -1, got %v %v", c.CPUPct(), c.MemPct())
	}
}

func TestStaleFor(t *testing.T) {
	u := &UI{stale: 15 * time.Minute}
	fast := HostRow{Latest: ParseCheckin("host=a\ninterval_min=5\n")}
	slow := HostRow{Latest: ParseCheckin("host=b\ninterval_min=360\n")}
	none := HostRow{Latest: ParseCheckin("host=c\n")}
	if u.staleFor(fast) != 15*time.Minute || u.staleFor(none) != 15*time.Minute {
		t.Errorf("short intervals should keep -stale: %v %v", u.staleFor(fast), u.staleFor(none))
	}
	if u.staleFor(slow) != 18*time.Hour {
		t.Errorf("6h interval should allow 18h, got %v", u.staleFor(slow))
	}
	slow.LastSeen = time.Now().Add(-10 * time.Hour)
	if u.status(slow) == "offline" {
		t.Error("a 6-hourly host quiet for 10h should not be offline")
	}
}

func TestAdminURL(t *testing.T) {
	if c := ParseCheckin("host=a\nadmin_url=https://10.0.0.5:9090\n"); c.Fields["admin_url"] != "https://10.0.0.5:9090" {
		t.Errorf("https admin_url dropped: %q", c.Fields["admin_url"])
	}
	if c := ParseCheckin("host=a\nadmin_url=javascript:alert(1)\n"); c.Fields["admin_url"] != "" {
		t.Errorf("javascript admin_url kept: %q", c.Fields["admin_url"])
	}
}
