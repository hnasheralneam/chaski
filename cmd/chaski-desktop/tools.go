package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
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
	settle      = 350 * time.Millisecond // click/drag/scroll settle time (override via delay_ms)
	fastSettle  = 150 * time.Millisecond // move/type/key settle time
	maxBatch    = 12
	maxDelayMs  = 5000
	jpegQuality = 82
	maxOutput   = 30_000
	runDefault  = 30
	runMax      = 600
)

var errTaken = errors.New("the user has taken control of the desktop. Wait until they give it back; do not work around it")

// desktop is what the agent can do. One action runs at a time.
type desktop struct{ mu sync.Mutex }

type point struct {
	X int `json:"x" jsonschema:"pixels from the left of the screenshot"`
	Y int `json:"y" jsonschema:"pixels from the top of the screenshot"`
}

type screenshotArgs struct {
	X      int    `json:"x,omitempty" jsonschema:"optional crop: pixels from the left"`
	Y      int    `json:"y,omitempty" jsonschema:"optional crop: pixels from the top"`
	Width  int    `json:"width,omitempty" jsonschema:"optional crop width in pixels"`
	Height int    `json:"height,omitempty" jsonschema:"optional crop height in pixels"`
	Format string `json:"format,omitempty" jsonschema:"png (default, lossless and fast for UIs) or jpeg (smaller for photos/video)"`
}

type computerAction struct {
	Action    string  `json:"action"`
	X         int     `json:"x,omitempty"`
	Y         int     `json:"y,omitempty"`
	FromX     *int    `json:"from_x,omitempty"`
	FromY     *int    `json:"from_y,omitempty"`
	ToX       int     `json:"to_x,omitempty"`
	ToY       int     `json:"to_y,omitempty"`
	Points    []point `json:"points,omitempty"`
	Button    string  `json:"button,omitempty"`
	Count     int     `json:"count,omitempty"`
	Direction string  `json:"direction,omitempty"`
	Text      string  `json:"text,omitempty"`
	DelayMs   *int    `json:"delay_ms,omitempty"`
}

type computerArgs struct {
	Action     string           `json:"action,omitempty" jsonschema:"click, double_click, move, drag, type, key, scroll, or wait"`
	X          int              `json:"x,omitempty" jsonschema:"pixels from the left of the screenshot"`
	Y          int              `json:"y,omitempty" jsonschema:"pixels from the top of the screenshot"`
	FromX      *int             `json:"from_x,omitempty" jsonschema:"drag alias for x: where to start"`
	FromY      *int             `json:"from_y,omitempty" jsonschema:"drag alias for y: where to start"`
	ToX        int              `json:"to_x,omitempty" jsonschema:"drag: where to let go"`
	ToY        int              `json:"to_y,omitempty" jsonschema:"drag: where to let go"`
	Points     []point          `json:"points,omitempty" jsonschema:"drag: optional sequence of {x,y} points to drag through smoothly"`
	Button     string           `json:"button,omitempty" jsonschema:"click and drag: left (default), middle, or right"`
	Count      int              `json:"count,omitempty" jsonschema:"click: 2 for a double click; scroll: steps, 3 by default"`
	Direction  string           `json:"direction,omitempty" jsonschema:"scroll: down (default), up, left, or right"`
	Text       string           `json:"text,omitempty" jsonschema:"type: the text; key: keys such as Return, ctrl+s, or alt+Tab, several separated by spaces; wait: seconds, up to 30"`
	DelayMs    *int             `json:"delay_ms,omitempty" jsonschema:"optional settle wait in milliseconds after the action (0 to 5000)"`
	Actions    []computerAction `json:"actions,omitempty" jsonschema:"optional batch of up to 12 actions to execute in sequence before taking one screenshot"`
	Screenshot *bool            `json:"screenshot,omitempty" jsonschema:"false leaves out the screenshot taken afterwards"`
	Format     string           `json:"format,omitempty" jsonschema:"screenshot format: png (default) or jpeg"`
}

type clipboardArgs struct {
	Action string `json:"action" jsonschema:"read or write"`
	Text   string `json:"text,omitempty" jsonschema:"write: text to place on the clipboard"`
}

type windowsArgs struct {
	Action string `json:"action" jsonschema:"list or focus"`
	ID     string `json:"id,omitempty" jsonschema:"focus: exact window ID from list"`
	Title  string `json:"title,omitempty" jsonschema:"focus: case-insensitive window title substring"`
}

type runArgs struct {
	Command    string `json:"command" jsonschema:"a Bash command"`
	Background bool   `json:"background,omitempty" jsonschema:"for programs with a window and servers: start it and return"`
	TimeoutSec int    `json:"timeout_sec,omitempty" jsonschema:"30 by default, 600 at most"`
}

func (d *desktop) handler(v *viewers) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "chaski-desktop", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "screenshot", Description: "See the desktop, or crop a region by passing x, y, width, height (the reply includes the crop offset for clicking in full-screen coordinates).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, a screenshotArgs) (*mcp.CallToolResult, any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if v.taken() {
				return nil, nil, errTaken
			}
			res, err := d.look(ctx, a)
			return res, nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "computer", Description: "Use the desktop's mouse and keyboard. Supports single actions or batching up to 12 actions via `actions`. Returns one screenshot afterwards (png by default; pass format: \"jpeg\" for photos/video)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a computerArgs) (*mcp.CallToolResult, any, error) {
			batch, err := expandBatch(a)
			if err != nil {
				return nil, nil, err
			}
			planned := make([]struct {
				action string
				steps  [][]string
				pause  time.Duration
			}, len(batch))
			for i, item := range batch {
				steps, pause, err := planAction(item)
				if err != nil {
					if len(batch) > 1 {
						return nil, nil, fmt.Errorf("step %d (%s): %w", i+1, item.Action, err)
					}
					return nil, nil, err
				}
				planned[i].action = item.Action
				planned[i].steps = steps
				planned[i].pause = pause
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
			for i, p := range planned {
				if v.taken() {
					return nil, nil, errTaken
				}
				for _, args := range p.steps {
					stepCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					out, err := exec.CommandContext(stepCtx, "xdotool", args...).CombinedOutput()
					cancel()
					if err != nil {
						if len(planned) > 1 {
							return nil, nil, fmt.Errorf("step %d (%s) failed: %v %s", i+1, p.action, err, bytes.TrimSpace(out))
						}
						return nil, nil, fmt.Errorf("%s failed: %v %s", p.action, err, bytes.TrimSpace(out))
					}
					if len(args) >= 2 && args[0] == "mousedown" {
						heldButton = args[1]
					} else if len(args) >= 2 && args[0] == "mouseup" {
						heldButton = ""
					}
				}
				if p.pause > 0 {
					select {
					case <-ctx.Done():
						return nil, nil, ctx.Err()
					case <-time.After(p.pause):
					}
				}
			}
			if a.Screenshot != nil && !*a.Screenshot {
				return text("done"), nil, nil
			}
			if v.taken() {
				return nil, nil, errTaken
			}
			res, err := d.look(ctx, screenshotArgs{Format: a.Format})
			return res, nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "clipboard", Description: "Read or write the desktop's X11 clipboard (useful for reliable unicode or multi-line paste)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a clipboardArgs) (*mcp.CallToolResult, any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if v.taken() {
				return nil, nil, errTaken
			}
			out, err := handleClipboard(ctx, a)
			if err != nil {
				return nil, nil, err
			}
			return text(out), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "windows", Description: "List visible desktop windows (with ID, title, and x,y wxh geometry) or focus a window by id or title substring."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a windowsArgs) (*mcp.CallToolResult, any, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if v.taken() {
				return nil, nil, errTaken
			}
			out, err := handleWindows(ctx, a)
			if err != nil {
				return nil, nil, err
			}
			return text(out), nil, nil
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

func (d *desktop) look(ctx context.Context, crop screenshotArgs) (*mcp.CallToolResult, error) {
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
	hasCrop := crop.X != 0 || crop.Y != 0 || crop.Width != 0 || crop.Height != 0
	format := strings.ToLower(strings.TrimSpace(crop.Format))
	if format == "" {
		format = "png"
	}
	if format != "png" && format != "jpeg" && format != "jpg" {
		return nil, fmt.Errorf("unknown format %q; use jpeg or png", crop.Format)
	}
	mime := "image/png"
	var rect, full image.Rectangle
	if hasCrop {
		data, rect, full, err = cropPNG(data, crop)
		if err != nil {
			return nil, err
		}
	} else {
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil {
			full = image.Rect(0, 0, cfg.Width, cfg.Height)
		}
	}
	if format == "jpeg" || format == "jpg" {
		data, err = pngToJPEG(data, jpegQuality)
		if err != nil {
			return nil, err
		}
		mime = "image/jpeg"
	}
	header := "Active window: " + cmp.Or(strings.TrimSpace(string(title)), "none")
	if !full.Empty() {
		header += fmt.Sprintf(" (%dx%d)", full.Dx(), full.Dy())
	}
	if hasCrop {
		header += fmt.Sprintf("\nCrop: x=%d y=%d w=%d h=%d (screen %dx%d). Add x,y to click inside the full screen.",
			rect.Min.X, rect.Min.Y, rect.Dx(), rect.Dy(), full.Dx(), full.Dy())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: header},
		&mcp.ImageContent{Data: data, MIMEType: mime},
	}}, nil
}

func pngToJPEG(data []byte, quality int) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode screenshot: %w", err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

func expandBatch(a computerArgs) ([]computerAction, error) {
	if len(a.Actions) > 0 {
		if len(a.Actions) > maxBatch {
			return nil, fmt.Errorf("actions supports at most %d items per call", maxBatch)
		}
		return a.Actions, nil
	}
	return []computerAction{{
		Action:    a.Action,
		X:         a.X,
		Y:         a.Y,
		FromX:     a.FromX,
		FromY:     a.FromY,
		ToX:       a.ToX,
		ToY:       a.ToY,
		Points:    a.Points,
		Button:    a.Button,
		Count:     a.Count,
		Direction: a.Direction,
		Text:      a.Text,
		DelayMs:   a.DelayMs,
	}}, nil
}

func handleClipboard(ctx context.Context, a clipboardArgs) (string, error) {
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "read", "get":
		out, err := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-o").Output()
		if err != nil {
			return "", nil // empty clipboard exits non-zero in xclip
		}
		return string(out), nil
	case "write", "set":
		// xclip forks a selection-owner daemon that inherits stdout/stderr; keep them attached to /dev/null
		// so Wait() returns as soon as xclip finishes reading stdin instead of blocking forever.
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cctx, "xclip", "-selection", "clipboard", "-i")
		cmd.Stdin = strings.NewReader(a.Text)
		cmd.WaitDelay = time.Second
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("clipboard write failed: %v", err)
		}
		return fmt.Sprintf("copied %d bytes to clipboard", len(a.Text)), nil
	default:
		return "", fmt.Errorf("unknown clipboard action %q; use read or write", a.Action)
	}
}

func handleWindows(ctx context.Context, a windowsArgs) (string, error) {
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "list":
		out, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", ".").Output()
		if err != nil {
			return "no visible windows", nil
		}
		var lines []string
		for _, id := range strings.Fields(string(out)) {
			name, err := exec.CommandContext(ctx, "xdotool", "getwindowname", id).Output()
			if err != nil {
				continue
			}
			title := strings.TrimSpace(string(name))
			if title == "" {
				continue
			}
			geom := ""
			if g, err := exec.CommandContext(ctx, "xdotool", "getwindowgeometry", "--shell", id).Output(); err == nil {
				kv := map[string]string{}
				for _, line := range strings.Split(string(g), "\n") {
					if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
						kv[k] = v
					}
				}
				if kv["WIDTH"] != "" && kv["HEIGHT"] != "" {
					geom = fmt.Sprintf(" (%s,%s %sx%s)", kv["X"], kv["Y"], kv["WIDTH"], kv["HEIGHT"])
				}
			}
			lines = append(lines, fmt.Sprintf("%s: %s%s", id, title, geom))
		}
		if len(lines) == 0 {
			return "no visible windows", nil
		}
		return strings.Join(lines, "\n"), nil
	case "focus", "activate":
		target := strings.TrimSpace(a.ID)
		if target == "" {
			want := strings.ToLower(strings.TrimSpace(a.Title))
			if want == "" {
				return "", errors.New("focus needs id or title")
			}
			out, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", ".").Output()
			if err != nil {
				return "", errors.New("no visible windows found")
			}
			for _, id := range strings.Fields(string(out)) {
				name, err := exec.CommandContext(ctx, "xdotool", "getwindowname", id).Output()
				if err == nil && strings.Contains(strings.ToLower(string(name)), want) {
					target = id
					break
				}
			}
			if target == "" {
				return "", fmt.Errorf("no visible window matching title %q", a.Title)
			}
		}
		if out, err := exec.CommandContext(ctx, "xdotool", "windowactivate", target).CombinedOutput(); err != nil {
			return "", fmt.Errorf("window focus failed: %v %s", err, bytes.TrimSpace(out))
		}
		name, _ := exec.CommandContext(ctx, "xdotool", "getwindowname", target).Output()
		return fmt.Sprintf("focused %s: %s", target, strings.TrimSpace(string(name))), nil
	default:
		return "", fmt.Errorf("unknown windows action %q; use list or focus", a.Action)
	}
}

func cropPNG(data []byte, a screenshotArgs) ([]byte, image.Rectangle, image.Rectangle, error) {
	if a.X < 0 || a.Y < 0 || a.Width <= 0 || a.Height <= 0 {
		return nil, image.Rectangle{}, image.Rectangle{}, errors.New("crop needs non-negative x, y and positive width, height")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, image.Rectangle{}, image.Rectangle{}, fmt.Errorf("decode screenshot: %w", err)
	}
	full := img.Bounds()
	rect := image.Rect(a.X, a.Y, a.X+a.Width, a.Y+a.Height).Intersect(full)
	if rect.Empty() {
		return nil, image.Rectangle{}, full, fmt.Errorf("crop (%d,%d %dx%d) is outside screen %dx%d", a.X, a.Y, a.Width, a.Height, full.Dx(), full.Dy())
	}
	type subImager interface {
		SubImage(r image.Rectangle) image.Image
	}
	si, ok := img.(subImager)
	if !ok {
		return nil, image.Rectangle{}, full, errors.New("screenshot image format cannot be cropped")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, si.SubImage(rect)); err != nil {
		return nil, image.Rectangle{}, full, fmt.Errorf("encode crop: %w", err)
	}
	return buf.Bytes(), rect, full, nil
}

var (
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9_]+(\+[A-Za-z0-9_]+)*$`)
	buttons    = map[string]string{"": "1", "left": "1", "middle": "2", "right": "3"}
	wheel      = map[string]string{"up": "4", "": "5", "down": "5", "left": "6", "right": "7"}
)

// plan turns an action into xdotool calls and the time to wait after them.
func plan(a computerArgs) (steps [][]string, pause time.Duration, err error) {
	return planAction(computerAction{
		Action:    a.Action,
		X:         a.X,
		Y:         a.Y,
		FromX:     a.FromX,
		FromY:     a.FromY,
		ToX:       a.ToX,
		ToY:       a.ToY,
		Points:    a.Points,
		Button:    a.Button,
		Count:     a.Count,
		Direction: a.Direction,
		Text:      a.Text,
		DelayMs:   a.DelayMs,
	})
}

func planAction(a computerAction) (steps [][]string, pause time.Duration, err error) {
	at := func(x, y int) []string { return []string{"mousemove", strconv.Itoa(x), strconv.Itoa(y)} }
	if a.X < 0 || a.Y < 0 || a.ToX < 0 || a.ToY < 0 {
		return nil, 0, errors.New("positions cannot be negative")
	}
	if a.FromX != nil {
		if *a.FromX < 0 {
			return nil, 0, errors.New("from_x cannot be negative")
		}
		if a.X == 0 {
			a.X = *a.FromX
		}
	}
	if a.FromY != nil {
		if *a.FromY < 0 {
			return nil, 0, errors.New("from_y cannot be negative")
		}
		if a.Y == 0 {
			a.Y = *a.FromY
		}
	}
	for _, p := range a.Points {
		if p.X < 0 || p.Y < 0 {
			return nil, 0, errors.New("drag points cannot be negative")
		}
	}
	action := strings.ToLower(strings.TrimSpace(a.Action))
	switch action {
	case "double", "double_click", "double-click", "doubleclick":
		action = "click"
		if a.Count == 0 {
			a.Count = 2
		}
	case "triple_click", "triple-click", "tripleclick":
		action = "click"
		if a.Count == 0 {
			a.Count = 3
		}
	case "left_click", "left-click":
		action = "click"
		if a.Button == "" {
			a.Button = "left"
		}
	case "right_click", "right-click":
		action = "click"
		if a.Button == "" {
			a.Button = "right"
		}
	case "middle_click", "middle-click":
		action = "click"
		if a.Button == "" {
			a.Button = "middle"
		}
	case "mouse_move", "hover":
		action = "move"
	case "type_text":
		action = "type"
	case "press", "hotkey", "key_press":
		action = "key"
	}
	button, ok := buttons[a.Button]
	if !ok {
		return nil, 0, fmt.Errorf("unknown button %q; use left, middle, or right", a.Button)
	}
	switch action {
	case "move":
		steps = [][]string{at(a.X, a.Y)}
	case "click":
		n := cmp.Or(a.Count, 1)
		if n < 1 || n > 3 {
			return nil, 0, errors.New("count must be 1 to 3")
		}
		steps = [][]string{{"mousemove", strconv.Itoa(a.X), strconv.Itoa(a.Y), "sleep", "0.03", "click", "--repeat", strconv.Itoa(n), "--delay", "80", button}}
	case "drag":
		if len(a.Points) > 0 {
			path := make([]point, 0, len(a.Points)+1)
			if a.X != 0 || a.Y != 0 || a.FromX != nil || a.FromY != nil {
				path = append(path, point{X: a.X, Y: a.Y})
			}
			path = append(path, a.Points...)
			if len(path) < 2 {
				return nil, 0, errors.New("drag needs at least two points (x,y and to_x,to_y, or 2+ entries in points)")
			}
			steps = append(steps, at(path[0].X, path[0].Y), []string{"mousedown", button})
			for _, p := range path[1:] {
				steps = append(steps, at(p.X, p.Y))
			}
			steps = append(steps, []string{"mouseup", button})
		} else {
			steps = append(steps, at(a.X, a.Y), []string{"mousedown", button})
			dx, dy := a.ToX-a.X, a.ToY-a.Y
			dist := math.Hypot(float64(dx), float64(dy))
			segs := min(max(int(dist/40), 2), 10)
			for i := 1; i <= segs; i++ {
				px := a.X + dx*i/segs
				py := a.Y + dy*i/segs
				steps = append(steps, at(px, py))
			}
			steps = append(steps, []string{"mouseup", button})
		}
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
		steps = [][]string{{"mousemove", strconv.Itoa(a.X), strconv.Itoa(a.Y), "click", "--repeat", strconv.Itoa(n), "--delay", "20", b}}
	case "wait":
		if a.Text == "" && a.DelayMs != nil {
			if *a.DelayMs < 0 || *a.DelayMs > maxDelayMs {
				return nil, 0, fmt.Errorf("delay_ms must be 0 to %d", maxDelayMs)
			}
			return nil, time.Duration(*a.DelayMs) * time.Millisecond, nil
		}
		sec, err := strconv.ParseFloat(cmp.Or(a.Text, "1"), 64)
		if err != nil || !(sec >= 0 && sec <= 30) {
			return nil, 0, errors.New("wait needs text with 0 to 30 seconds (or delay_ms)")
		}
		return nil, time.Duration(sec * float64(time.Second)), nil
	case "screenshot":
		return nil, 0, errors.New(`screenshot is a separate tool; call tool "screenshot" (optionally with x, y, width, height to crop a region)`)
	default:
		return nil, 0, fmt.Errorf("unknown action %q; valid actions are click, double_click, move, drag, type, key, scroll, or wait (for a screenshot, call tool \"screenshot\")", a.Action)
	}
	pause = settle
	switch action {
	case "move", "type", "key":
		pause = fastSettle
	}
	if a.DelayMs != nil {
		if *a.DelayMs < 0 || *a.DelayMs > maxDelayMs {
			return nil, 0, fmt.Errorf("delay_ms must be 0 to %d", maxDelayMs)
		}
		pause = time.Duration(*a.DelayMs) * time.Millisecond
	}
	return steps, pause, nil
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
