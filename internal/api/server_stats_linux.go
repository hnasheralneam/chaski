//go:build linux

package api

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type cpuSample struct {
	idle  uint64
	total uint64
}

var (
	cpuMu     sync.Mutex
	lastCPU   cpuSample
	hasCPU    bool
)

func fillPlatformStats(stats *ServerStats, diskPath string) {
	if up, ok := readSystemUptime(); ok {
		stats.SystemUptimeSeconds = up
	}
	if l1, l5, l15, ok := readLoadAvg(); ok {
		stats.CPU.Load1 = &l1
		stats.CPU.Load5 = &l5
		stats.CPU.Load15 = &l15
	}
	if pct, ok := sampleCPUUsage(); ok {
		stats.CPU.UsagePct = &pct
	}
	if mem, ok := readMemInfo(); ok {
		stats.Memory = mem
	}
	if rss, ok := readProcessRSS(); ok {
		stats.Process.RSSBytes = rss
	}
	if disk, ok := readDiskUsage(diskPath); ok {
		stats.Disk = disk
	}
}

func readSystemUptime() (int64, bool) {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || secs < 0 {
		return 0, false
	}
	return int64(secs), true
}

func readLoadAvg() (float64, float64, float64, bool) {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0, false
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	l1, err1 := strconv.ParseFloat(fields[0], 64)
	l5, err2 := strconv.ParseFloat(fields[1], 64)
	l15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return l1, l5, l15, true
}

func readCPUSample() (cpuSample, bool) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuSample{}, false
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuSample{}, false
	}
	var total, idle uint64
	for i, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			continue
		}
		total += v
		// idle (index 3) and iowait (index 4)
		if i == 3 || i == 4 {
			idle += v
		}
	}
	if total == 0 {
		return cpuSample{}, false
	}
	return cpuSample{idle: idle, total: total}, true
}

func sampleCPUUsage() (float64, bool) {
	cpuMu.Lock()
	defer cpuMu.Unlock()

	cur, ok := readCPUSample()
	if !ok {
		return 0, false
	}
	if !hasCPU {
		first := cur
		time.Sleep(100 * time.Millisecond)
		second, ok := readCPUSample()
		if !ok {
			lastCPU = first
			hasCPU = true
			return 0, false
		}
		lastCPU = second
		hasCPU = true
		return cpuPct(first, second)
	}
	prev := lastCPU
	lastCPU = cur
	return cpuPct(prev, cur)
}

func cpuPct(prev, cur cpuSample) (float64, bool) {
	if cur.total <= prev.total {
		return 0, false
	}
	dTotal := float64(cur.total - prev.total)
	var dIdle float64
	if cur.idle > prev.idle {
		dIdle = float64(cur.idle - prev.idle)
	}
	pct := (1.0 - dIdle/dTotal) * 100.0
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	return pct, true
}

func readMemInfo() (*MemoryStats, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil, false
	}
	defer f.Close()

	vals := map[string]uint64{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		// /proc/meminfo reports kB (KiB).
		vals[key] = v * 1024
	}
	total := vals["MemTotal"]
	if total == 0 {
		return nil, false
	}
	avail, ok := vals["MemAvailable"]
	if !ok {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	if avail > total {
		avail = total
	}
	used := total - avail
	swapTotal := vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	var swapUsed uint64
	if swapTotal > swapFree {
		swapUsed = swapTotal - swapFree
	}
	return &MemoryStats{
		TotalBytes:     total,
		UsedBytes:      used,
		AvailableBytes: avail,
		UsedPct:        float64(used) / float64(total) * 100.0,
		SwapTotalBytes: swapTotal,
		SwapUsedBytes:  swapUsed,
	}, true
}

func readProcessRSS() (uint64, bool) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return kb * 1024, true
	}
	return 0, false
}

func readDiskUsage(path string) (*DiskStats, bool) {
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err != nil {
		return nil, false
	}
	if fs.Bsize <= 0 || fs.Blocks == 0 {
		return nil, false
	}
	bsize := uint64(fs.Bsize)
	total := fs.Blocks * bsize
	free := fs.Bavail * bsize
	if free > total {
		free = total
	}
	used := total - free
	return &DiskStats{
		Path:       path,
		TotalBytes: total,
		UsedBytes:  used,
		FreeBytes:  free,
		UsedPct:    float64(used) / float64(total) * 100.0,
	}, true
}
