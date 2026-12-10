package monitor

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ServiceStatus represents systemd status of a core infrastructure daemon.
type ServiceStatus struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	State  string `json:"state"`
}

// Snapshot represents a point-in-time server resource and service reading.
type Snapshot struct {
	Timestamp     time.Time       `json:"timestamp"`
	Hostname      string          `json:"hostname"`
	CPUCores      int             `json:"cpu_cores"`
	CPUPercent    float64         `json:"cpu_percent"`
	Load1         float64         `json:"load_1"`
	Load5         float64         `json:"load_5"`
	Load15        float64         `json:"load_15"`
	RAMTotalBytes uint64          `json:"ram_total_bytes"`
	RAMUsedBytes  uint64          `json:"ram_used_bytes"`
	RAMPercent    float64         `json:"ram_percent"`
	SwapTotal     uint64          `json:"swap_total_bytes"`
	SwapUsed      uint64          `json:"swap_used_bytes"`
	SwapPercent   float64         `json:"swap_percent"`
	DiskTotal     uint64          `json:"disk_total_bytes"`
	DiskUsed      uint64          `json:"disk_used_bytes"`
	DiskPercent   float64         `json:"disk_percent"`
	UptimeSeconds uint64          `json:"uptime_seconds"`
	PanelRSSBytes uint64          `json:"panel_rss_bytes"`
	Services      []ServiceStatus `json:"services"`
}

var coreServices = []string{
	"cloudflared",
	"caddy",
	"postgresql",
	"redis-server",
	"supervisor",
}

func trackedServiceNames(devMode bool) []string {
	out := make([]string, 0, len(coreServices)+3)
	out = append(out, "cloudflared", "caddy")
	if devMode {
		out = append(out, "php8.3-fpm")
	} else {
		addedPHP := false
		for _, ver := range []string{"8.3", "8.4", "8.5"} {
			if _, err := os.Stat("/usr/sbin/php-fpm" + ver); err == nil {
				out = append(out, "php"+ver+"-fpm")
				addedPHP = true
			}
		}
		if !addedPHP {
			out = append(out, "php8.3-fpm")
		}
	}
	out = append(out, "postgresql")
	if !devMode {
		if _, err := os.Stat("/usr/sbin/mariadbd"); err == nil {
			out = append(out, "mariadb")
		} else if _, err := os.Stat("/usr/sbin/mysqld"); err == nil {
			out = append(out, "mariadb")
		}
	}
	out = append(out, "redis-server", "supervisor")
	return out
}

// Collector samples /proc metrics and systemd unit states efficiently.
type Collector struct {
	devMode  bool
	mu       sync.Mutex
	prevIdle uint64
	prevTot  uint64
	hasPrev  bool
}

// NewCollector constructs a system metrics Collector.
func NewCollector(devMode bool) *Collector {
	return &Collector{devMode: devMode}
}

// Collect reads CPU, RAM, Swap, Disk, Uptime, Panel RSS, and systemd unit states.
func (c *Collector) Collect(ctx context.Context) Snapshot {
	snap := Snapshot{
		Timestamp: time.Now().UTC(),
		CPUCores:  runtime.NumCPU(),
	}
	if hn, err := os.Hostname(); err == nil {
		snap.Hostname = hn
	}

	snap.CPUPercent = c.readCPU()
	snap.Load1, snap.Load5, snap.Load15 = readLoadAvg()
	snap.UptimeSeconds = readUptime()
	snap.RAMTotalBytes, snap.RAMUsedBytes, snap.SwapTotal, snap.SwapUsed = readMemInfo()
	if snap.RAMTotalBytes > 0 {
		snap.RAMPercent = float64(snap.RAMUsedBytes) / float64(snap.RAMTotalBytes) * 100
	}
	if snap.SwapTotal > 0 {
		snap.SwapPercent = float64(snap.SwapUsed) / float64(snap.SwapTotal) * 100
	}
	snap.DiskTotal, snap.DiskUsed = readDisk("/")
	if snap.DiskTotal > 0 {
		snap.DiskPercent = float64(snap.DiskUsed) / float64(snap.DiskTotal) * 100
	}
	snap.PanelRSSBytes = readSelfRSS()
	snap.Services = c.readServices(ctx)
	return snap
}

func (c *Collector) readCPU() float64 {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	lines := strings.SplitN(string(raw), "\n", 2)
	if len(lines) == 0 {
		return 0
	}
	fields := strings.Fields(lines[0])
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0
	}
	var total, idle uint64
	for i := 1; i < len(fields); i++ {
		val, _ := strconv.ParseUint(fields[i], 10, 64)
		total += val
		if i == 4 || i == 5 { // idle + iowait
			idle += val
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasPrev {
		c.prevIdle = idle
		c.prevTot = total
		c.hasPrev = true
		return 0
	}
	dTot := total - c.prevTot
	dIdle := idle - c.prevIdle
	c.prevTot = total
	c.prevIdle = idle
	if dTot == 0 {
		return 0
	}
	pct := float64(dTot-dIdle) / float64(dTot) * 100
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

func readLoadAvg() (l1, l5, l15 float64) {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) >= 3 {
		l1, _ = strconv.ParseFloat(fields[0], 64)
		l5, _ = strconv.ParseFloat(fields[1], 64)
		l15, _ = strconv.ParseFloat(fields[2], 64)
	}
	return
}

func readUptime() uint64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	f, _ := strconv.ParseFloat(fields[0], 64)
	return uint64(f)
}

func readMemInfo() (ramTot, ramUsed, swapTot, swapUsed uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()

	var memAvail, memFree, swapFree uint64
	var hasAvail bool
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		kb, _ := strconv.ParseUint(fields[1], 10, 64)
		bytesVal := kb * 1024
		switch key {
		case "MemTotal":
			ramTot = bytesVal
		case "MemAvailable":
			memAvail = bytesVal
			hasAvail = true
		case "MemFree":
			memFree = bytesVal
		case "SwapTotal":
			swapTot = bytesVal
		case "SwapFree":
			swapFree = bytesVal
		}
	}
	if hasAvail {
		if ramTot >= memAvail {
			ramUsed = ramTot - memAvail
		}
	} else if ramTot >= memFree {
		ramUsed = ramTot - memFree
	}
	if swapTot >= swapFree {
		swapUsed = swapTot - swapFree
	}
	return
}

func readDisk(path string) (total, used uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	total = st.Blocks * uint64(st.Bsize)
	avail := st.Bavail * uint64(st.Bsize)
	if total >= avail {
		used = total - avail
	}
	return total, used
}

func readSelfRSS() uint64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0
	}
	pages, _ := strconv.ParseUint(fields[1], 10, 64)
	return pages * uint64(os.Getpagesize())
}

func (c *Collector) readServices(ctx context.Context) []ServiceStatus {
	svcs := trackedServiceNames(c.devMode)
	out := make([]ServiceStatus, 0, len(svcs))
	for _, svc := range svcs {
		cctx, cancel := context.WithTimeout(ctx, time.Second)
		cmd := exec.CommandContext(cctx, "systemctl", "is-active", svc)
		raw, err := cmd.Output()
		cancel()
		state := strings.TrimSpace(string(raw))
		if state == "" {
			if c.devMode && err != nil {
				state = "inactive"
			} else if err != nil {
				state = "inactive"
			}
		}
		out = append(out, ServiceStatus{
			Name:   svc,
			Active: state == "active",
			State:  state,
		})
	}
	return out
}
