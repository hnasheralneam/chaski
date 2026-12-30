package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsUpdateReopensChaski(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's here")
	temp := filepath.Join(dir, "download")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log.txt")
	installer, app := filepath.Join(temp, "setup.cmd"), filepath.Join(dir, "app.cmd")
	for path, body := range map[string]string{
		installer: "@echo installed %*>>\"" + log + "\"\r\n",
		app:       "@echo opened>>\"" + log + "\"\r\n@exit\r\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	running := exec.Command("powershell.exe", "-NoProfile", "-Command", "Start-Sleep 3; Add-Content -LiteralPath "+psQuote(log)+" closed")
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = running.Wait() }()
	// The app is opened without waiting for it, so the script waits a little at the end for its line.
	script := windowsUpdateScript(running.Process.Pid, installer, app, temp) + "\nStart-Sleep 3"
	if out, err := shell(t.Context(), script).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(raw))
	if len(lines) < 4 || lines[0] != "closed" || lines[1] != "installed" || lines[2] != "/VERYSILENT" || lines[len(lines)-1] != "opened" {
		t.Fatalf("%q", raw)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("the download is still there: %v", err)
	}
}
