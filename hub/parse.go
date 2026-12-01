package main

import (
	"bufio"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Disk is one filesystem from a disk=mount|size_kb|used_kb|pct line.
type Disk struct {
	Mount  string `json:"mount"`
	SizeKB int64  `json:"size_kb"`
	UsedKB int64  `json:"used_kb"`
	Pct    int    `json:"pct"`
}

// GPU is one card from a gpu=index|name|util|mem_used_mb|mem_total_mb|temp_c line.
type GPU struct {
	Index      string `json:"index"`
	Name       string `json:"name"`
	Util       int    `json:"util_pct"`
	MemUsedMB  int    `json:"mem_used_mb"`
	MemTotalMB int    `json:"mem_total_mb"`
	TempC      int    `json:"temp_c"`
}

// Drive is one SMART report from a smart=id|model|status|temp_c|power_on_hours|detail line.
type Drive struct {
	ID           string `json:"id"`
	Model        string `json:"model"`
	Status       string `json:"status"` // ok, warn, FAILING
	TempC        int    `json:"temp_c"` // -1 = unknown
	PowerOnHours int    `json:"power_on_hours"`
	Detail       string `json:"detail"`
}

// Checkin is one report from an agent.
type Checkin struct {
	Host     string            `json:"host"`
	Received time.Time         `json:"received"`
	Addr     string            `json:"addr"`
	Fields   map[string]string `json:"fields"`
	Disks    []Disk            `json:"disks"`
	GPUs     []GPU             `json:"gpus"`
	Drives   []Drive           `json:"drives"`
	Warnings []string          `json:"warnings"`
}

var hostRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ParseCheckin reads the agent's key=value lines. Unknown keys are kept in Fields;
// disk, gpu and warn may repeat. Malformed lines are skipped, never fatal.
func ParseCheckin(body string) Checkin {
	c := Checkin{Fields: map[string]string{}, Disks: []Disk{}, GPUs: []GPU{}, Drives: []Drive{}, Warnings: []string{}}
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "disk":
			p := strings.Split(v, "|")
			if len(p) < 4 {
				continue
			}
			c.Disks = append(c.Disks, Disk{Mount: p[0], SizeKB: atoi64(p[1]), UsedKB: atoi64(p[2]), Pct: atoi(p[3])})
		case "gpu":
			p := strings.Split(v, "|")
			if len(p) < 6 {
				continue
			}
			c.GPUs = append(c.GPUs, GPU{Index: p[0], Name: p[1], Util: atoi(p[2]), MemUsedMB: atoi(p[3]), MemTotalMB: atoi(p[4]), TempC: atoi(p[5])})
		case "smart":
			p := strings.SplitN(v, "|", 6)
			if len(p) < 5 {
				continue
			}
			d := Drive{ID: p[0], Model: p[1], Status: p[2], TempC: atoi(p[3]), PowerOnHours: atoi(p[4])}
			if len(p) == 6 {
				d.Detail = p[5]
			}
			if d.Model == "" {
				d.Model = d.ID
			}
			c.Drives = append(c.Drives, d)
		case "warn":
			if v != "" && len(c.Warnings) < 100 {
				c.Warnings = append(c.Warnings, v)
			}
		default:
			if len(c.Fields) < 200 {
				c.Fields[k] = v
			}
		}
	}
	c.Host = cleanHost(c.Fields["host"])
	// Only plain web links become "admin" buttons on the dashboard.
	if u := c.Fields["admin_url"]; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		delete(c.Fields, "admin_url")
	}
	return c
}

func cleanHost(h string) string {
	h = hostRe.ReplaceAllString(strings.TrimSpace(h), "-")
	h = strings.Trim(h, "-.")
	if len(h) > 64 {
		h = h[:64]
	}
	return strings.ToLower(h)
}

// atoi also accepts decimals ("45.62" from newer NVIDIA drivers) and truncates them.
func atoi(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	f, _ := strconv.ParseFloat(s, 64)
	return int(f)
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// Num returns a numeric field, or 0.
func (c Checkin) Num(key string) float64 {
	f, _ := strconv.ParseFloat(c.Fields[key], 64)
	return f
}

// MemPct is memory in use as a percent of total, or -1 if unknown.
func (c Checkin) MemPct() float64 {
	t := c.Num("mem_total_kb")
	if t <= 0 {
		return -1
	}
	return c.Num("mem_used_kb") * 100 / t
}

// CPUPct is CPU busy percent, or -1 if the agent didn't report it.
func (c Checkin) CPUPct() float64 {
	if _, ok := c.Fields["cpu_pct"]; !ok {
		return -1
	}
	return c.Num("cpu_pct")
}

// DiskMax is the fullest filesystem.
func (c Checkin) DiskMax() (Disk, bool) {
	var best Disk
	found := false
	for _, d := range c.Disks {
		if !found || d.Pct > best.Pct {
			best, found = d, true
		}
	}
	return best, found
}

// GPUMax returns the busiest GPU's utilization and the hottest GPU's temperature, or -1s.
func (c Checkin) GPUMax() (util, temp int) {
	util, temp = -1, -1
	for _, g := range c.GPUs {
		util = max(util, g.Util)
		temp = max(temp, g.TempC)
	}
	return util, temp
}
