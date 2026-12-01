package main

import "testing"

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
