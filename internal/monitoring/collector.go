// Package monitoring samples host metrics (CPU, memory, disk, network, load)
// from /proc and statfs. It has no dependencies beyond the standard library.
package monitoring

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Metrics struct {
	At            time.Time `json:"at"`
	CPUPercent    float64   `json:"cpu_percent"`
	CPUCores      int       `json:"cpu_cores"`
	Load1         float64   `json:"load_1"`
	RAMTotalBytes int64     `json:"ram_total_bytes"`
	RAMUsedBytes  int64     `json:"ram_used_bytes"`
	DiskTotal     int64     `json:"disk_total_bytes"`
	DiskUsed      int64     `json:"disk_used_bytes"`
	NetRxBps      int64     `json:"net_rx_bps"` // bits per second, all non-loopback interfaces
	NetTxBps      int64     `json:"net_tx_bps"`
}

func (m Metrics) RAMPercent() float64 {
	if m.RAMTotalBytes == 0 {
		return 0
	}
	return float64(m.RAMUsedBytes) / float64(m.RAMTotalBytes) * 100
}

func (m Metrics) DiskPercent() float64 {
	if m.DiskTotal == 0 {
		return 0
	}
	return float64(m.DiskUsed) / float64(m.DiskTotal) * 100
}

// Collector keeps the previous sample to turn counters into rates.
type Collector struct {
	Proc     string // "/proc" (overridable in tests)
	DiskPath string // filesystem to report (the storage root)

	mu       sync.Mutex
	prevCPU  [2]uint64 // busy, total
	prevNet  [2]uint64 // rx, tx bytes
	prevTime time.Time
}

func NewCollector(diskPath string) *Collector { return &Collector{Proc: "/proc", DiskPath: diskPath} }

// Sample reads the current metrics. Rates (CPU, network) need two samples;
// the first call reports them as 0.
func (c *Collector) Sample() Metrics {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().UTC()
	m := Metrics{At: now}

	busy, total, cores := c.readCPU()
	m.CPUCores = cores
	if c.prevCPU[1] > 0 && total > c.prevCPU[1] {
		m.CPUPercent = float64(busy-c.prevCPU[0]) / float64(total-c.prevCPU[1]) * 100
	}
	c.prevCPU = [2]uint64{busy, total}

	m.RAMTotalBytes, m.RAMUsedBytes = c.readMem()
	m.Load1 = c.readLoad()

	rx, tx := c.readNet()
	if !c.prevTime.IsZero() {
		secs := now.Sub(c.prevTime).Seconds()
		if secs > 0 && rx >= c.prevNet[0] && tx >= c.prevNet[1] {
			m.NetRxBps = int64(float64(rx-c.prevNet[0]) * 8 / secs)
			m.NetTxBps = int64(float64(tx-c.prevNet[1]) * 8 / secs)
		}
	}
	c.prevNet = [2]uint64{rx, tx}
	c.prevTime = now

	if c.DiskPath != "" {
		var st syscall.Statfs_t
		if syscall.Statfs(c.DiskPath, &st) == nil {
			m.DiskTotal = int64(st.Blocks) * int64(st.Bsize)
			m.DiskUsed = m.DiskTotal - int64(st.Bavail)*int64(st.Bsize)
		}
	}
	return m
}

func (c *Collector) readCPU() (busy, total uint64, cores int) {
	f, err := os.Open(filepath.Join(c.Proc, "stat"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "cpu" && len(fields) >= 5 {
			var vals []uint64
			for _, s := range fields[1:] {
				v, _ := strconv.ParseUint(s, 10, 64)
				vals = append(vals, v)
			}
			for i, v := range vals {
				if i >= 8 { // guest time is already counted in user/nice
					break
				}
				total += v
			}
			idle := vals[3]
			if len(vals) > 4 {
				idle += vals[4] // iowait
			}
			busy = total - idle
		} else if strings.HasPrefix(fields[0], "cpu") {
			cores++
		}
	}
	return
}

func (c *Collector) readMem() (total, used int64) {
	f, err := os.Open(filepath.Join(c.Proc, "meminfo"))
	if err != nil {
		return
	}
	defer f.Close()
	var avail int64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		}
	}
	return total, total - avail
}

func (c *Collector) readLoad() float64 {
	b, err := os.ReadFile(filepath.Join(c.Proc, "loadavg"))
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func (c *Collector) readNet() (rx, tx uint64) {
	f, err := os.Open(filepath.Join(c.Proc, "net", "dev"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "lo" || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "br-") {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fields[0], 10, 64)
		t, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += r
		tx += t
	}
	return
}
