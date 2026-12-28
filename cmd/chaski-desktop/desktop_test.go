package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func post(t *testing.T, url, body string, want int) map[string]any {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s: %d, want %d: %s", url, resp.StatusCode, want, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestLiveView(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "vnc.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { // a display that repeats what it hears
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c) }()
		}
	}()
	v := newViewers(sock)
	mux := http.NewServeMux()
	mux.Handle("POST /ticket", authorized("secret-secret-secret", http.HandlerFunc(v.handleTicket)))
	mux.Handle("POST /control", authorized("secret-secret-secret", http.HandlerFunc(v.handleControl)))
	mux.HandleFunc("GET /vnc", v.serve)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	post(t, srv.URL+"/ticket?key=wrong", "", 401)
	post(t, srv.URL+"/ticket", "", 401)
	ticket := post(t, srv.URL+"/ticket?key=secret-secret-secret", "", 200)["ticket"].(string)
	control := func(ticket, on string, want int) {
		t.Helper()
		post(t, srv.URL+"/control?key=secret-secret-secret", `{"ticket":"`+ticket+`","on":`+on+`}`, want)
	}
	control(ticket, "true", 409) // not connected yet

	view := "ws" + strings.TrimPrefix(srv.URL, "http") + "/vnc?ticket="
	if _, _, err := websocket.DefaultDialer.Dial(view+"made-up", nil); err == nil {
		t.Fatal("let in with a made-up ticket")
	}
	ws, _, err := websocket.DefaultDialer.Dial(view+ticket, http.Header{"Origin": {"null"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := websocket.DefaultDialer.Dial(view+ticket, nil); err == nil {
		t.Fatal("a ticket worked twice")
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := ws.ReadMessage(); err != nil || string(got) != "hello" {
		t.Fatalf("%q %v", got, err)
	}

	control(ticket, "true", 200)
	if !v.taken() {
		t.Fatal("control was not taken")
	}
	ws.Close()
	for deadline := time.Now().Add(5 * time.Second); v.taken(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("closing the page must give control back")
		}
	}
}

func TestPlan(t *testing.T) {
	steps, _, err := plan(computerArgs{Action: "type", Text: "--help $(id)"})
	if err != nil || strings.Join(steps[0], "|") != "type|--delay|12|--|--help $(id)" {
		t.Fatalf("%v %v", steps, err)
	}
	// Forgiven aliases
	steps, _, err = plan(computerArgs{Action: "double", X: 10, Y: 20})
	if err != nil || len(steps) != 1 || strings.Join(steps[0], "|") != "mousemove|10|20|sleep|0.03|click|--repeat|2|--delay|80|1" {
		t.Fatalf("double alias: %v %v", steps, err)
	}
	steps, _, err = plan(computerArgs{Action: "right_click", X: 10, Y: 20})
	if err != nil || len(steps) != 1 || strings.Join(steps[0], "|") != "mousemove|10|20|sleep|0.03|click|--repeat|1|--delay|80|3" {
		t.Fatalf("right_click alias: %v %v", steps, err)
	}
	steps, _, err = plan(computerArgs{Action: "hover", X: 5, Y: 6})
	if err != nil || strings.Join(steps[0], "|") != "mousemove|5|6" {
		t.Fatalf("hover alias: %v %v", steps, err)
	}
	// Drag with from_x/from_y alias and smooth interpolation
	fx, fy := 100, 200
	steps, _, err = plan(computerArgs{Action: "drag", FromX: &fx, FromY: &fy, ToX: 300, ToY: 200})
	if err != nil || strings.Join(steps[0], "|") != "mousemove|100|200" || steps[1][0] != "mousedown" || steps[len(steps)-1][0] != "mouseup" || len(steps) < 5 {
		t.Fatalf("drag alias: %v %v", steps, err)
	}
	// Multi-point drag
	steps, _, err = plan(computerArgs{Action: "drag", Points: []point{{10, 10}, {20, 30}, {50, 40}}})
	if err != nil || len(steps) != 5 || steps[1][0] != "mousedown" || steps[4][0] != "mouseup" {
		t.Fatalf("multi-point drag: %v %v", steps, err)
	}
	// Actionable screenshot error
	if _, _, err := plan(computerArgs{Action: "screenshot"}); err == nil || !strings.Contains(err.Error(), `tool "screenshot"`) {
		t.Fatalf("expected screenshot hint error, got: %v", err)
	}
	neg := -1
	for _, bad := range []computerArgs{
		{},
		{Action: "key", Text: "--window"},
		{Action: "key"},
		{Action: "type"},
		{Action: "click", X: -1},
		{Action: "click", Button: "4"},
		{Action: "wait", Text: "NaN"},
		{Action: "scroll", Direction: "in"},
		{Action: "drag", FromX: &neg},
		{Action: "drag", Points: []point{{10, 10}}},
		{Action: "drag", Points: []point{{10, -2}, {20, 20}}},
	} {
		if _, _, err := plan(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestCropPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 80))
	img.Set(25, 30, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	cropped, rect, full, err := cropPNG(buf.Bytes(), screenshotArgs{X: 20, Y: 25, Width: 200, Height: 20})
	if err != nil {
		t.Fatal(err)
	}
	if full != image.Rect(0, 0, 100, 80) || rect != image.Rect(20, 25, 100, 45) {
		t.Fatalf("unexpected bounds: rect=%v full=%v", rect, full)
	}
	decoded, err := png.Decode(bytes.NewReader(cropped))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 80 || decoded.Bounds().Dy() != 20 {
		t.Fatalf("unexpected crop size: %v", decoded.Bounds())
	}
	for _, bad := range []screenshotArgs{{X: -1, Width: 10, Height: 10}, {Width: 0, Height: 10}, {X: 500, Y: 500, Width: 10, Height: 10}} {
		if _, _, _, err := cropPNG(buf.Bytes(), bad); err == nil {
			t.Errorf("accepted bad crop %+v", bad)
		}
	}
	jpegBytes, err := pngToJPEG(buf.Bytes(), jpegQuality)
	if err != nil || len(jpegBytes) < 100 || jpegBytes[0] != 0xff || jpegBytes[1] != 0xd8 {
		t.Fatalf("expected valid jpeg bytes, err=%v len=%d", err, len(jpegBytes))
	}
}

func TestBatchAndSettle(t *testing.T) {
	// Single action uses fastSettle for type/key/move and settle for click
	_, pType, err := plan(computerArgs{Action: "type", Text: "hi"})
	if err != nil || pType != fastSettle {
		t.Fatalf("type settle=%v err=%v", pType, err)
	}
	_, pClick, err := plan(computerArgs{Action: "click", X: 1, Y: 2})
	if err != nil || pClick != settle {
		t.Fatalf("click settle=%v err=%v", pClick, err)
	}
	ms := 250
	_, pCustom, err := plan(computerArgs{Action: "click", X: 1, Y: 2, DelayMs: &ms})
	if err != nil || pCustom != 250*time.Millisecond {
		t.Fatalf("custom delay=%v err=%v", pCustom, err)
	}
	badMs := 99999
	if _, _, err := plan(computerArgs{Action: "click", X: 1, Y: 2, DelayMs: &badMs}); err == nil {
		t.Fatal("accepted out-of-range delay_ms")
	}
	// Batching
	batch, err := expandBatch(computerArgs{Actions: []computerAction{
		{Action: "click", X: 10, Y: 20},
		{Action: "type", Text: "Ada"},
	}})
	if err != nil || len(batch) != 2 {
		t.Fatalf("expandBatch: %v %v", batch, err)
	}
	// Forgive action + actions passed together (models often send action: "actions")
	if b, err := expandBatch(computerArgs{Action: "actions", Actions: []computerAction{{Action: "click"}}}); err != nil || len(b) != 1 {
		t.Fatalf("expected action+actions to be forgiven, got %v %v", b, err)
	}
	// wait honors delay_ms when text is empty
	wMs := 400
	if _, pWait, err := plan(computerArgs{Action: "wait", DelayMs: &wMs}); err != nil || pWait != 400*time.Millisecond {
		t.Fatalf("wait delay_ms=%v err=%v", pWait, err)
	}
	tooMany := make([]computerAction, maxBatch+1)
	if _, err := expandBatch(computerArgs{Actions: tooMany}); err == nil {
		t.Fatal("accepted batch larger than maxBatch")
	}
}

func TestLookRejectsIncompleteCrop(t *testing.T) {
	bin := t.TempDir()
	shot := filepath.Join(t.TempDir(), "screen.png")
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"scrot":   "#!/bin/sh\ncp \"$FAKE_SCREENSHOT\" \"$2\"\n",
		"xdotool": "#!/bin/sh\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_SCREENSHOT", shot)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := (&desktop{}).look(context.Background(), screenshotArgs{X: 1, Y: 1}); err == nil {
		t.Fatal("accepted an x/y-only crop without width and height")
	}
}

func TestRun(t *testing.T) {
	for want, a := range map[string]runArgs{
		"hi":                      {Command: "echo hi"},
		"exit status 3":           {Command: "exit 3"},
		"stopped after 1 seconds": {Command: "sleep 20 & wait", TimeoutSec: 1},
		"Started, process group":  {Command: "sleep 1.5", Background: true},
		"It ended right away":     {Command: "no-such-program-here", Background: true},
	} {
		if out, err := run(context.Background(), a); err != nil || !strings.Contains(out, want) {
			t.Errorf("%q: %q %v", want, out, err)
		}
	}
}
