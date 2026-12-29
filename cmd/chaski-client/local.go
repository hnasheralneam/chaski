package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const installerURL = "https://mychaski.dev/install.sh"

// waitForEnter leaves a failed installation on the screen, and lets a finished one be read.
const waitForEnter = `
if [ "$code" = 0 ]; then echo "Chaski is ready. Go back to its window."; else echo "Chaski was not installed. The reason is above."; fi
if [ "$code" != 0 ]; then printf 'Press Enter to close this window.'; read -r _; fi
`

// blocker is something the user has to set up first.
type blocker struct {
	Title string   `json:"title"`
	Steps []string `json:"steps"`
	Link  string   `json:"link"`
}

// installation is a Chaski that install.sh set up on this computer.
type installation struct{ dir, address, token string }

// The folders are the ones install.sh chooses by itself. ~/chaski is often a clone of the source.
const findScript = `
for d in "$HOME/chaski" "$HOME/chaski-app"; do
  [ ! -f "$d/.installing" ] || continue
  for f in "$d/.env" "$d/data/.env"; do
    if grep -Eq '^(CHASKI_PORT|CHASKI_LISTEN_ADDR)=.' "$f" 2>/dev/null; then
      printf 'DIR=%s\n' "$d"
      cat "$f"
      exit 0
    fi
  done
done
`

func findInstallation(ctx context.Context) *installation {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := hostScript(ctx, findScript)
	if err != nil {
		return nil
	}
	return parseInstallation(string(out))
}

func parseInstallation(out string) *installation {
	values := map[string]string{}
	for line := range strings.Lines(out) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if _, seen := values[key]; ok && !seen {
			values[key] = strings.Trim(value, `"'`)
		}
	}
	port := values["CHASKI_PORT"]
	if port == "" {
		_, port, _ = net.SplitHostPort(values["CHASKI_LISTEN_ADDR"])
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || values["DIR"] == "" {
		return nil
	}
	return &installation{dir: values["DIR"], address: "http://localhost:" + port, token: values["AUTH_TOKEN"]}
}

// startScript starts what install.sh set up, the way it is started at boot. Apps on a Mac get a short PATH.
func startScript(dir string) string {
	return "cd " + quote(dir) + ` || exit
PATH="$PATH:/usr/local/bin:/opt/homebrew/bin:$HOME/.docker/bin:$HOME/.orbstack/bin"
if [ -x ./compose ]; then ./compose up -d; elif [ -f docker-compose.yml ]; then docker compose up -d; fi
if [ -f data/.env ]; then
  unit="chaski-$(printf '%s' "$PWD" | cksum | cut -d ' ' -f1)"
  systemctl --user start "$unit" 2>/dev/null || { [ -x ./start.sh ] && nohup ./start.sh >/dev/null 2>&1 & }
fi
true
`
}

// wake waits for the installation to answer, and starts it if it does not.
func (i *installation) wake(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	u, err := url.Parse(i.address)
	if err != nil {
		return err
	}
	started := false
	for try := 0; ; try++ {
		if _, err := status(ctx, u); err == nil {
			return nil
		}
		if try == 3 && !started {
			started = true
			_, _ = hostScript(ctx, startScript(i.dir))
		}
		if try > 40 || ctx.Err() != nil {
			return notice("Chaski is installed in " + i.dir + ", but it does not answer. If it runs in Docker Desktop, open that first.")
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// installScript downloads and runs install.sh. It asks for nothing but a password; the welcome screen says what it does.
func installScript(source string, port int) string {
	return fmt.Sprintf(`cd "$HOME" || exit
dir="$HOME/chaski"
if [ ! -f "$dir/.installing" ] && [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then dir="$HOME/chaski-app"; fi
script="$(mktemp)" || exit
if command -v curl >/dev/null 2>&1; then curl -fsSL %[1]s -o "$script"; else wget -qO "$script" %[1]s; fi &&
  sh "$script" --yes --dir "$dir" --port %[2]d
code=$?
rm -f "$script"
exit $code`, quote(source), port)
}

func install(ctx context.Context) error {
	source := os.Getenv("CHASKI_INSTALL_URL")
	if source == "" {
		source = installerURL
	}
	code, err := runInTerminal(ctx, installScript(source, freePort(8085)))
	if err != nil {
		return err
	}
	if code != 0 {
		return notice("The installation did not finish. You can try again; it continues where it stopped.")
	}
	return nil
}

// freePort is the first port from start on that nothing uses.
func freePort(start int) int {
	for port := start; port < start+100; port++ {
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			_ = l.Close()
			return port
		}
	}
	return start
}

// quote makes one word of s for sh.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
