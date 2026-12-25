package defaults

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"chaski/internal/config"
)

func TestInstall(t *testing.T) {
	home := filepath.Join(t.TempDir(), "new", "home")
	path := func(name string) string { return filepath.Join(home, name) }
	read := func(name string) string {
		t.Helper()
		raw, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(path(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	install := func(want bool) {
		t.Helper()
		if created, err := Install(home); err != nil || created != want {
			t.Fatalf("created = %v, err = %v", created, err)
		}
	}

	install(true)
	if info, err := os.Stat(path(".env")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf(".env = %v, %v", info, err)
	}
	header, err := config.LoadSnapshot(home)
	if err != nil || len(header.Tools) < 20 {
		t.Fatalf("a new home must have a working prompt and tools: %v", err)
	}

	prompt, read1, edit := read("system_prompt.md"), read("tools/read.json"), read("tools/edit.json")
	write("system_prompt.md", "mine")
	write("config.yaml", "")
	write("tools/edit.json", "from the last release")
	_ = os.Remove(path("tools/browser.json"))
	_ = os.Remove(path("tools/read.json"))
	var manifest map[string]string
	if err := json.Unmarshal([]byte(read(manifestName)), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["tools/edit.json"] = hash([]byte("from the last release"))
	delete(manifest, "tools/read.json") // as if this release were the first with it
	raw, _ := json.Marshal(manifest)
	write(manifestName, string(raw))

	install(false)
	if read("system_prompt.md") != "mine" || read("config.yaml") != "" {
		t.Fatal("the user's changes were lost")
	}
	if _, err := os.Stat(path("tools/browser.json")); err == nil {
		t.Fatal("a deleted tool came back")
	}
	if read("tools/edit.json") != edit || read("tools/read.json") != read1 {
		t.Fatal("unchanged and new defaults must be brought up to date")
	}

	// A home from before the manifest keeps what differs.
	_ = os.Remove(path(manifestName))
	install(false)
	if read("system_prompt.md") != "mine" || prompt == "mine" {
		t.Fatal("an edited prompt was replaced")
	}
}
