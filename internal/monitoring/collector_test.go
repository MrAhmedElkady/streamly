package monitoring

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeProc(t *testing.T, dir, stat, net string) {
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "net"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "net", "dev"), []byte(net), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"), []byte("MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 250 kB\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), []byte("1.50 1.00 0.50 1/100 1\n"), 0o644))
}

const netHeader = "Inter-|   Receive\n face |bytes    packets\n"

func TestCollectorRates(t *testing.T) {
	dir := t.TempDir()
	c := &Collector{Proc: dir}
	writeProc(t, dir, "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 100 0 100 800 0 0 0 0 0 0\ncpu1 0 0 0 0 0 0 0 0 0 0\n",
		netHeader+"    lo: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0\n  eth0: 1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0\n")
	first := c.Sample()
	assert.Zero(t, first.CPUPercent)
	assert.Equal(t, 2, first.CPUCores)
	assert.Equal(t, int64(1024000), first.RAMTotalBytes)
	assert.Equal(t, int64(750*1024), first.RAMUsedBytes)
	assert.InDelta(t, 1.5, first.Load1, 0.001)

	c.prevTime = c.prevTime.Add(-time.Second) // pretend a second passed
	writeProc(t, dir, "cpu  150 0 150 900 0 0 0 0 0 0\ncpu0 0 0 0 0 0 0 0 0 0 0\ncpu1 0 0 0 0 0 0 0 0 0 0\n",
		netHeader+"    lo: 9999999 1 0 0 0 0 0 0 9999999 1 0 0 0 0 0 0\n  eth0: 2000 1 0 0 0 0 0 0 4000 1 0 0 0 0 0 0\n")
	second := c.Sample()
	assert.InDelta(t, 50, second.CPUPercent, 0.1, "100 busy out of 200 ticks")
	assert.InDelta(t, 8000, second.NetRxBps, 200, "1000 bytes/s = 8000 bit/s, loopback excluded")
	assert.InDelta(t, 16000, second.NetTxBps, 400)
}

func TestCollectorRealHost(t *testing.T) {
	c := NewCollector(t.TempDir())
	c.Sample()
	time.Sleep(200 * time.Millisecond)
	m := c.Sample()
	assert.Positive(t, m.RAMTotalBytes)
	assert.Positive(t, m.DiskTotal)
	assert.GreaterOrEqual(t, m.CPUPercent, 0.0)
	assert.LessOrEqual(t, m.CPUPercent, 100.0)
}

func TestParseNvidiaSMI(t *testing.T) {
	gpus := parseNvidiaSMI("0, NVIDIA GeForce RTX 3060, 37, 52, 18, 1820, 12288, 61\n1, Tesla T4, [N/A], 0, 0, 5, 15360, 40\n")
	require.Len(t, gpus, 2)
	assert.Equal(t, "NVIDIA GeForce RTX 3060", gpus[0].Name)
	assert.InDelta(t, 52, gpus[0].EncUtil, 0.01)
	assert.EqualValues(t, 12288, gpus[0].MemTotalMB)
	assert.InDelta(t, 0, gpus[1].Util, 0.01, "[N/A] reads as 0")
}
