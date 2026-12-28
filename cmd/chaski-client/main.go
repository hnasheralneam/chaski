// chaski-client opens Chaski's web UI and hosts an outbound command connection.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"chaski/internal/device"
	"github.com/gorilla/websocket"
)

func endpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || strings.HasSuffix(u.Host, ":") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("enter an instance origin such as https://chaski.example.com")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (ip.IsLoopback() || u.Hostname() == "localhost")) {
		return nil, errors.New("HTTPS required outside loopback")
	}
	u.Path = ""
	return u, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	raw, err := dialog(ctx, "entry", "Chaski instance URL")
	if err != nil {
		return
	}
	u, err := endpoint(strings.TrimSpace(raw))
	if err != nil {
		_, _ = dialog(ctx, "info", err.Error())
		return
	}
	token, err := dialog(ctx, "password", "Sign-in token for "+u.Host)
	if err != nil || token == "" {
		return
	}
	origin := u.String()
	browser := browserPath()
	profile, err := os.MkdirTemp("", "chaski-client-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(profile)
	browserCtx, cancelBrowser := context.WithCancel(ctx)
	window := exec.CommandContext(browserCtx, browser, "--app="+origin, "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check", "--disable-background-mode")
	if err := window.Start(); err != nil {
		cancelBrowser()
		_, _ = dialog(ctx, "info", err.Error())
		return
	}
	defer func() {
		cancelBrowser()
		_ = window.Wait()
	}()
	u.Scheme = map[string]string{"http": "ws", "https": "wss"}[u.Scheme]
	u.Path = "/api/devices/connect"
	name, _ := os.Hostname()
	u.RawQuery = url.Values{"name": {name + " · " + runtime.GOOS}}.Encode()
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, response, err := dialer.DialContext(ctx, u.String(), http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		msg := "Computer access unavailable. Check your connection and sign-in token."
		if response != nil && response.StatusCode == 404 {
			msg = "Upgrade Chaski to enable computer access."
		}
		_, _ = dialog(ctx, "info", msg)
		return
	}
	link := device.New(conn)
	finished := make(chan struct{})
	go func() { defer close(finished); serve(ctx, link, origin, name, dialog) }()
	control, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-link.Done; cancel() }()
	_, _ = dialog(control, "info", "Connected to "+origin+" as "+name+". Close this dialog to disconnect computer access.")
	conn.Close()
	<-finished
}

type active struct {
	key    string
	cancel context.CancelFunc
}

func serve(ctx context.Context, link *device.Link, origin, name string, prompt func(context.Context, string, string) (string, error)) {
	ctx, stop := context.WithCancel(ctx)
	var mu sync.Mutex
	grants := map[string]bool{}
	jobs := map[string]active{}
	var workers sync.WaitGroup
	link.Read(func(m device.Message) {
		mu.Lock()
		defer mu.Unlock()
		switch m.Type {
		case "cancel":
			if job, ok := jobs[m.ID]; ok {
				job.cancel()
			}
		case "revoke":
			delete(grants, m.Session)
			for _, job := range jobs {
				if job.key == m.Session {
					job.cancel()
				}
			}
		case "ask", "run":
			if _, exists := jobs[m.ID]; exists || m.Session == "" {
				return
			}
			if m.Type == "run" && !grants[m.Session] {
				_ = link.Send(device.Message{Type: "done", ID: m.ID, Text: "access revoked"})
				return
			}
			task, cancel := context.WithCancel(ctx)
			jobs[m.ID] = active{m.Session, cancel}
			workers.Go(func() {
				defer cancel()
				var err error
				if m.Type == "ask" {
					_, err = prompt(task, "question", fmt.Sprintf("Allow %s to run shell commands as your user on %s for session %s? Regular approval rules apply, including full access. Commands may send output to the instance.", origin, name, m.Text))
					mu.Lock()
					if err == nil && task.Err() == nil {
						grants[m.Session] = true
					} else {
						err = errors.New("computer access declined")
					}
					mu.Unlock()
				} else {
					err = run(task, m, link)
				}
				mu.Lock()
				delete(jobs, m.ID)
				mu.Unlock()
				reply := device.Message{Type: "done", ID: m.ID}
				if err != nil {
					reply.Text = err.Error()
				}
				_ = link.Send(reply)
			})
		}
	})
	stop()
	workers.Wait()
}

type stream struct {
	link *device.Link
	id   string
}

func outputText(data []byte) string {
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

func (s stream) Write(data []byte) (int, error) {
	return len(data), s.link.Send(device.Message{Type: "output", ID: s.id, Text: outputText(data)})
}

func commandResult(cmd *exec.Cmd, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		if cmd.ProcessState.Success() {
			return nil
		}
		return fmt.Errorf("exit status %d", cmd.ProcessState.ExitCode())
	}
	return err
}

func run(ctx context.Context, m device.Message, link *device.Link) error {
	dir := m.Cwd
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, dir)
	}
	cmd := shell(ctx, m.Text)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), m.Env...)
	cmd.Stdout = stream{link, m.ID}
	cmd.Stderr = cmd.Stdout
	cmd.WaitDelay = time.Second
	return runCommand(cmd, m.Text)
}
