//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func detectLinuxPackageKind() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if err := exec.Command("dpkg-query", "-W", "-f=${Status}", "chaski-client").Run(); err == nil {
		return "deb"
	}
	if err := exec.Command("rpm", "-q", "chaski-client").Run(); err == nil {
		return "rpm"
	}
	if _, err := exec.LookPath("dnf"); err == nil {
		return "rpm"
	}
	return "deb"
}

func applyUpdate(ctx context.Context, assetPath, tempDir string) (res applyResult, keepDir bool, err error) {
	if runtime.GOOS == "darwin" {
		return applyMacUpdate(assetPath, tempDir)
	}
	return applyLinuxUpdate(ctx, assetPath)
}

func macAppBundlePath(exePath string) (string, bool) {
	exePath = filepath.Clean(exePath)
	// Expected: .../Chaski.app/Contents/MacOS/chaski-client
	macOS := filepath.Dir(exePath)
	contents := filepath.Dir(macOS)
	app := filepath.Dir(contents)
	if filepath.Base(macOS) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(app, ".app") {
		return app, true
	}
	return "", false
}

func dirWritable(path string) bool {
	f, err := os.CreateTemp(path, ".chaski-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func applyMacUpdate(dmgPath, tempDir string) (applyResult, bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return applyResult{}, false, err
	}
	appPath, ok := macAppBundlePath(exe)
	if !ok || !dirWritable(filepath.Dir(appPath)) {
		// Fall back to opening the verified disk image so the user can drag Chaski to Applications.
		if openErr := exec.Command("open", dmgPath).Start(); openErr != nil {
			return applyResult{}, false, notice("Could not open the downloaded update image.")
		}
		return applyResult{
			restart: false,
			message: "Update image opened. Drag Chaski to Applications to finish updating.",
		}, true, nil
	}

	cmd := exec.Command("sh", "-c", macUpdateScript(os.Getpid(), dmgPath, appPath, tempDir))
	if err := cmd.Start(); err != nil {
		return applyResult{}, false, err
	}
	_ = cmd.Process.Release()
	return applyResult{
		restart: true,
		message: "Installing update and restarting Chaski…",
	}, true, nil
}

// macUpdateScript waits for Chaski to close, replaces it with the one in the disk image, and opens
// it again. If that fails, the old version is opened with an explanation.
func macUpdateScript(pid int, dmg, app, tempDir string) string {
	return fmt.Sprintf(`
set -e
pid=%d
dmg=%s
app=%s
tmpdir=%s
stage="${app}.new"
backup="${app}.old"
mount="$(mktemp -d)"
finish() {
  code=$?
  set +e
  hdiutil detach "$mount" -quiet 2>/dev/null
  rmdir "$mount" 2>/dev/null
  rm -rf "$tmpdir" "$stage"
  open -a "$app"
  if [ "$code" != 0 ]; then
    osascript -e 'display dialog "Chaski could not be updated. You can download the new version from mychaski.dev." with title "Chaski" buttons {"OK"}' >/dev/null 2>&1
  fi
}
trap finish EXIT
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
hdiutil attach "$dmg" -mountpoint "$mount" -nobrowse -readonly -quiet
src="$mount/Chaski.app"
test -d "$src"
codesign --verify --strict "$src"
rm -rf "$stage" "$backup"
ditto "$src" "$stage"
mv "$app" "$backup"
if ! mv "$stage" "$app"; then
  mv "$backup" "$app"
  exit 1
fi
rm -rf "$backup"
`, pid, quote(dmg), quote(app), quote(tempDir))
}

func applyLinuxUpdate(ctx context.Context, pkgPath string) (applyResult, bool, error) {
	var script string
	if strings.HasSuffix(pkgPath, ".rpm") {
		script = fmt.Sprintf(`if command -v dnf >/dev/null 2>&1; then sudo dnf install -y %[1]s; else sudo rpm -Uvh %[1]s; fi`, quote(pkgPath))
	} else {
		script = fmt.Sprintf(`sudo apt-get install -y %[1]s || { sudo dpkg -i %[1]s && sudo apt-get install -f -y; }`, quote(pkgPath))
	}
	code, err := runInTerminal(ctx, script)
	if err != nil {
		return applyResult{}, false, err
	}
	if code != 0 {
		return applyResult{}, false, notice("The update did not finish. You can try again.")
	}
	return applyResult{
		restart: false,
		message: "Update installed. Close and reopen Chaski to use the new version.",
	}, false, nil
}
