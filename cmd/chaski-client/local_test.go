package main

import "testing"

func TestParseInstallation(t *testing.T) {
	for _, c := range []struct {
		out  string
		want *installation
	}{
		{"DIR=/home/a/chaski\n# note\nCHASKI_MODE=container\nAUTH_TOKEN=abc=\nCHASKI_BIND=127.0.0.1\nCHASKI_PORT=8090\n", &installation{"/home/a/chaski", "http://localhost:8090", "abc="}},
		{"DIR=/home/a/chaski\nAUTH_TOKEN='abc'\nCHASKI_LISTEN_ADDR=0.0.0.0:8085\n", &installation{"/home/a/chaski", "http://localhost:8085", "abc"}},
		{"", nil},
		{"DIR=/x\nCHASKI_PORT=evil/\n", nil},
	} {
		got := parseInstallation(c.out)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%q: %+v, want %+v", c.out, got, c.want)
		}
	}
}
