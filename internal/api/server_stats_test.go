package api

import (
	"encoding/json"
	"math"
	"testing"
)

func TestServerStatsEndpoint(t *testing.T) {
	s := newSite(t, "")
	raw := s.do("GET", "/api/server/stats", "", 200)
	var got ServerStats
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("invalid json: %v: %s", err, raw)
	}
	if got.CPU.Cores <= 0 {
		t.Errorf("expected positive cpu cores, got %d", got.CPU.Cores)
	}
	if got.Process.Goroutines <= 0 {
		t.Errorf("expected positive goroutines, got %d", got.Process.Goroutines)
	}
	if got.OS == "" || got.Arch == "" || got.GoVersion == "" {
		t.Errorf("expected os/arch/go_version populated, got %+v", got)
	}
}

func TestCPUPct(t *testing.T) {
	tests := []struct {
		name string
		prev cpuSample
		cur  cpuSample
		want float64
		ok   bool
	}{
		{name: "no delta", prev: cpuSample{idle: 100, total: 200}, cur: cpuSample{idle: 100, total: 200}, ok: false},
		{name: "half busy", prev: cpuSample{idle: 100, total: 200}, cur: cpuSample{idle: 150, total: 300}, want: 50, ok: true},
		{name: "fully idle", prev: cpuSample{idle: 100, total: 200}, cur: cpuSample{idle: 200, total: 300}, want: 0, ok: true},
		{name: "fully busy", prev: cpuSample{idle: 100, total: 200}, cur: cpuSample{idle: 100, total: 300}, want: 100, ok: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := cpuPct(tc.prev, tc.cur)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && math.Abs(got-tc.want) > 0.01 {
				t.Fatalf("got %.2f, want %.2f", got, tc.want)
			}
		})
	}
}
