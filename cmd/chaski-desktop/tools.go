package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	settle     = 500 * time.Millisecond // what a click or key needs to show
	maxOutput  = 30_000
	runDefault = 30
	runMax     = 600
)

var errTaken = errors.New("the user has taken control of the desktop. Wait until they give it back; do not work around it")

// desktop is what the agent can do. One action runs at a time.
type desktop struct{ mu sync.Mutex }

type computerArgs struct {
	Action     string `json:"action" jsonschema:"click, move, drag, type, key, scroll, or wait"`
	X          int    `json:"x,omitempty" jsonschema:"pixels from the left of the screenshot"`
	Y          int    `json:"y,omitempty" jsonschema:"pixels from the top of the screenshot"`
	ToX        int    `json:"to_x,omitempty" jsonschema:"drag: where to let go"`
	ToY        int    `json:"to_y,omitempty" jsonschema:"drag: where to let go"`
	Button     string `json:"button,omitempty" jsonschema:"click and drag: left (default), middle, or right"`
	Count      int    `json:"count,omitempty" jsonschema:"click: 2 for a double click; scroll: steps, 3 by default"`
	Direction  string `json:"direction,omitempty" jsonschema:"scroll: down (default), up, left, or right"`
	Text       string `json:"text,omitempty" jsonschema:"type: the text; key: keys such as Return, ctrl+s, or alt+Tab, several separated by spaces; wait: seconds, up to 30"`
	Screenshot *bool  `json:"screenshot,omitempty" jsonschema:"false leaves out the screenshot taken afterwards"`
}

type runArgs struct {
	Command    string `json:"command" jsonschema:"a Bash command"`
	Background bool   `json:"background,omitempty" jsonschema:"for programs with a window and servers: start it and return"`
	TimeoutSec int    `json:"timeout_sec,omitempty" jsonschema:"30 by default, 600 at most"`
}

func (d *desktop) handler(v *viewers) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "chaski-desktop", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "screenshot", Description: "See the desktop.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if v.taken() {
				return nil, nil, errTaken
			}
			res, err := d.look(ctx)
			return res, nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "computer", Description: "Use the desktop's mouse and keyboard. Returns a screenshot taken half a second later."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a computerArgs) (*mcp.CallToolResult, any, error) {
			steps, pause, err := plan(a)
			if err != nil {
				return nil, nil, err
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			if v.taken() {
				return nil, nil, errTaken
			}
			heldButton := ""
			defer func() {
				if heldButton != "" {
					cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_ = exec.CommandContext(cleanupCtx, "xdotool", "mouseup", heldButton).Run()
				}
			}()
			for _, args := range steps {
				if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
					return nil, nil, fmt.Errorf("%s failed: %v %s", a.Action, err, bytes.TrimSpace(out))
				}
				if len(args) >= 2 && args[0] == "mousedown" {
					heldButton = args[1]
				} else if len(args) >= 2 && args[0] == "mouseup" {
					heldButton = ""
				}
			}
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(pause):
			}
			if a.Screenshot != nil && !*a.Screenshot {
				return text("done"), nil, nil
			}
			if v.taken() {
				return nil, nil, errTaken
			}
			res, err := d.look(ctx)
			return res, nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "run", Description: "Run a command on the desktop's machine, as a user with sudo. It starts in /projects, which is shared with Chaski. Install programs with sudo apt-get."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a runArgs) (*mcp.CallToolResult, any, error) {
			if v.taken() {
				return nil, nil, errTaken
			}
			out, err := run(ctx, a)
			if err != nil {
				return nil, nil, err
			}
			return text(out), nil, nil
		})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func (d *desktop) look(ctx context.Context) (*mcp.CallToolResult, error) {
	dir, err := os.MkdirTemp("", "shot")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "screen.png")
	if out, err := exec.CommandContext(ctx, "scrot", "--pointer", path).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("no screenshot; the desktop may still be starting: %v %s", err, bytes.TrimSpace(out))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	title, _ := exec.CommandContext(ctx, "xdotool", "getactivewindow", "getwindowname").Output()
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "Active window: " + cmp.Or(strings.TrimSpace(string(title)), "none")},
		&mcp.ImageContent{Data: data, MIMEType: "image/png"},
	}}, nil
}

var (
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9_]+(\+[A-Za-z0-9_]+)*$`)
	buttons    = map[string]string{"": "1", "left": "1", "middle": "2", "right": "3"}
	wheel      = map[string]string{"up": "4", "": "5", "down": "5", "left": "6", "right": "7"}
)

// plan turns an action into xdotool calls and the time to wait after them.
func plan(a computerArgs) (steps [][]string, pause time.Duration, err error) {
	at := func(x, y int) []string { return []string{"mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y)} }
	if a.X < 0 || a.Y < 0 || a.ToX < 0 || a.ToY < 0 {
		return nil, 0, errors.New("positions cannot be negative")
	}
	button, ok := buttons[a.Button]
	if !ok {
		return nil, 0, fmt.Errorf("unknown button %q", a.Button)
	}
	switch a.Action {
	case "move":
		steps = [][]string{at(a.X, a.Y)}
	case "click":
		n := cmp.Or(a.Count, 1)
		if n < 1 || n > 3 {
			return nil, 0, errors.New("count must be 1 to 3")
		}
		steps = [][]string{at(a.X, a.Y), {"click", "--repeat", strconv.Itoa(n), "--delay", "80", button}}
	case "drag":
		steps = [][]string{at(a.X, a.Y), {"mousedown", button}, at((a.X+a.ToX)/2, (a.Y+a.ToY)/2), at(a.ToX, a.ToY), {"mouseup", button}}
	case "type":
		if a.Text == "" {
			return nil, 0, errors.New("type needs text")
		}
		steps = [][]string{{"type", "--delay", "12", "--", a.Text}}
	case "key":
		keys := strings.Fields(a.Text)
		if len(keys) == 0 {
			return nil, 0, errors.New("key needs text, such as Return or ctrl+s")
		}
		for _, k := range keys {
			if !keyPattern.MatchString(k) {
				return nil, 0, fmt.Errorf("unknown key %q; use names such as Return, Escape, or ctrl+shift+t", k)
			}
		}
		steps = [][]string{append([]string{"key", "--delay", "40", "--"}, keys...)}
	case "scroll":
		b, ok := wheel[a.Direction]
		n := cmp.Or(a.Count, 3)
		if !ok || n < 1 || n > 50 {
			return nil, 0, errors.New("scroll needs a direction of up, down, left, or right, and a count of 1 to 50")
		}
		steps = [][]string{at(a.X, a.Y), {"click", "--repeat", strconv.Itoa(n), "--delay", "20", b}}
	case "wait":
		sec, err := strconv.ParseFloat(cmp.Or(a.Text, "1"), 64)
		if err != nil || !(sec >= 0 && sec <= 30) {
			return nil, 0, errors.New("wait needs text with 0 to 30 seconds")
		}
		return nil, time.Duration(sec * float64(time.Second)), nil
	default:
		return nil, 0, fmt.Errorf("unknown action %q", a.Action)
	}
	return steps, settle, nil
}

const maxRunBuffer = 64 << 10

type runTailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *runTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= maxRunBuffer {
		b.buf = append(b.buf[:0], p[len(p)-maxRunBuffer:]...)
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - maxRunBuffer; over > 0 {
		copy(b.buf, b.buf[over:])
		b.buf = b.buf[:maxRunBuffer]
	}
	return len(p), nil
}

func (b *runTailBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf)
}

func run(ctx context.Context, a runArgs) (string, error) {
	if strings.TrimSpace(a.Command) == "" {
		return "", errors.New("run needs a command")
	}
	sec := min(max(cmp.Or(a.TimeoutSec, runDefault), 1), runMax)
	if a.Background {
		f, err := os.CreateTemp("", "run-*.log")
		if err != nil {
			return "", err
		}
		defer f.Close()
		cmd := bash(context.Background(), a.Command)
		cmd.Stdout, cmd.Stderr = f, f
		if err := cmd.Start(); err != nil {
			_ = os.Remove(f.Name())
			return "", err
		}
		ended := make(chan error, 1)
		readDone := make(chan struct{})
		go func() {
			ended <- cmd.Wait()
			<-readDone
			_ = os.Remove(f.Name())
		}()
		select {
		case err := <-ended:
			var out []byte
			if rf, rerr := os.Open(f.Name()); rerr == nil {
				out, _ = io.ReadAll(io.LimitReader(rf, maxRunBuffer))
				_ = rf.Close()
			}
			close(readDone)
			return fmt.Sprintf("It ended right away (%s).\n%s", outcome(err), clip(out)), nil
		case <-time.After(time.Second):
			close(readDone)
			return fmt.Sprintf("Started, process group %d. Its output goes to %s.", cmd.Process.Pid, f.Name()), nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(sec)*time.Second)
	defer cancel()
	var out runTailBuffer
	cmd := bash(ctx, a.Command)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Sprintf("%s\n[stopped after %d seconds; use background for programs that keep running]", clip(out.Bytes()), sec), nil
	}
	if err != nil {
		return fmt.Sprintf("%s\n[%s]", clip(out.Bytes()), outcome(err)), nil
	}
	return cmp.Or(clip(out.Bytes()), "[no output]"), nil
}

// bash runs a command in a process group of its own, so that stopping it stops everything it started.
func bash(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func outcome(err error) string {
	if err == nil {
		return "exit status 0"
	}
	return err.Error()
}

// clip keeps the start and the end of long output.
func clip(b []byte) string {
	s := strings.ToValidUTF8(strings.TrimSpace(string(b)), "?")
	if len(s) <= maxOutput {
		return s
	}
	return strings.ToValidUTF8(s[:maxOutput/3], "") + "\n[… left out …]\n" + strings.ToValidUTF8(s[len(s)-maxOutput*2/3:], "")
}
