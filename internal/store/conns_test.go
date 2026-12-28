package store

import "testing"

func TestMaxConns(t *testing.T) {
	for _, tc := range []struct {
		asked string
		cpus  int
		want  int32
	}{{"", 2, 16}, {"", 8, 32}, {"", 64, 40}, {"12", 64, 12}, {"1", 8, 4}, {"nonsense", 2, 16}, {"-3", 2, 16}} {
		if got := maxConns(tc.asked, tc.cpus); got != tc.want {
			t.Errorf("maxConns(%q, %d) = %d, want %d", tc.asked, tc.cpus, got, tc.want)
		}
	}
}
