package api

import (
	"net/http"
	"os"
	"runtime"
	"time"
)

var serverStartedAt = time.Now()

type ServerStats struct {
	CollectedAt         time.Time        `json:"collected_at"`
	Hostname            string           `json:"hostname,omitempty"`
	OS                  string           `json:"os"`
	Arch                string           `json:"arch"`
	GoVersion           string           `json:"go_version"`
	UptimeSeconds       int64            `json:"uptime_seconds"`
	SystemUptimeSeconds int64            `json:"system_uptime_seconds,omitempty"`
	CPU                 CPUStats         `json:"cpu"`
	Memory              *MemoryStats     `json:"memory,omitempty"`
	Disk                *DiskStats       `json:"disk,omitempty"`
	Process             ProcessStats     `json:"process"`
}

type CPUStats struct {
	Cores    int      `json:"cores"`
	UsagePct *float64 `json:"usage_pct,omitempty"`
	Load1    *float64 `json:"load_1,omitempty"`
	Load5    *float64 `json:"load_5,omitempty"`
	Load15   *float64 `json:"load_15,omitempty"`
}

type MemoryStats struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsedPct        float64 `json:"used_pct"`
	SwapTotalBytes uint64  `json:"swap_total_bytes,omitempty"`
	SwapUsedBytes  uint64  `json:"swap_used_bytes,omitempty"`
}

type DiskStats struct {
	Path       string  `json:"path"`
	TotalBytes uint64  `json:"total_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsedPct    float64 `json:"used_pct"`
}

type ProcessStats struct {
	RSSBytes       uint64 `json:"rss_bytes,omitempty"`
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	HeapSysBytes   uint64 `json:"heap_sys_bytes"`
	SysBytes       uint64 `json:"sys_bytes"`
	Goroutines     int    `json:"goroutines"`
	NumGC          uint32 `json:"num_gc"`
}

func (s *Server) collectServerStats() ServerStats {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	hostname, _ := os.Hostname()
	stats := ServerStats{
		CollectedAt:   time.Now().UTC(),
		Hostname:      hostname,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		GoVersion:     runtime.Version(),
		UptimeSeconds: int64(time.Since(serverStartedAt).Seconds()),
		CPU: CPUStats{
			Cores: runtime.NumCPU(),
		},
		Process: ProcessStats{
			HeapAllocBytes: mem.HeapAlloc,
			HeapSysBytes:   mem.HeapSys,
			SysBytes:       mem.Sys,
			Goroutines:     runtime.NumGoroutine(),
			NumGC:          mem.NumGC,
		},
	}

	diskPath := s.home
	if diskPath == "" && s.cfg != nil {
		diskPath = s.cfg.Workspace.Path
	}
	if diskPath == "" {
		diskPath = "."
	}
	fillPlatformStats(&stats, diskPath)
	return stats
}

// handleServerStats returns current host and process resource usage.
func (s *Server) handleServerStats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.collectServerStats())
}
