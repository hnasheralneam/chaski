//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacUpdateScript(t *testing.T) {
	for _, tc := range []struct{ name, codesign, version, calls string }{
		{"installs and reopens", "exit 0", "new", "open"},
		{"a bad update reopens the old version", "exit 1", "old", "open osascript"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin, app, temp, log := filepath.Join(dir, "bin"), filepath.Join(dir, "it's", "Chaski.app"), filepath.Join(dir, "download"), filepath.Join(dir, "log")
			for _, d := range []string{bin, app, temp} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, body string) {
				if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(app, "version"), "old")
			for name, body := range map[string]string{
				"hdiutil":   `if [ "$1" = attach ]; then mkdir "$4/Chaski.app"; printf new >"$4/Chaski.app/version"; else rm -r "$2/Chaski.app"; fi`,
				"codesign":  tc.codesign,
				"ditto":     `cp -R "$1" "$2"`,
				"open":      `echo open >>"$LOG"`,
				"osascript": `echo osascript >>"$LOG"`,
			} {
				write(filepath.Join(bin, name), "#!/bin/sh\n"+body+"\n")
			}
			done := exec.Command("true")
			if err := done.Run(); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-c", macUpdateScript(done.Process.Pid, filepath.Join(temp, "Chaski.dmg"), app, temp))
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "LOG="+log)
			out, _ := cmd.CombinedOutput()
			version, _ := os.ReadFile(filepath.Join(app, "version"))
			calls, _ := os.ReadFile(log)
			if string(version) != tc.version || strings.Join(strings.Fields(string(calls)), " ") != tc.calls {
				t.Fatalf("version %q, calls %q, output %s", version, calls, out)
			}
			for _, gone := range []string{temp, app + ".new", app + ".old"} {
				if _, err := os.Stat(gone); !os.IsNotExist(err) {
					t.Fatalf("%s is still there", gone)
				}
			}
		})
	}
}
