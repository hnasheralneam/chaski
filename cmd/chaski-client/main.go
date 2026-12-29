// chaski-client opens Chaski's web UI and hosts an outbound command connection.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"chaski/internal/device"
)

// notice is an error in words for the user.
type notice string

func (n notice) Error() string { return string(n) }

// endpoint reads the address of a server. People may leave out the scheme.
func endpoint(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		scheme := "https://"
		if host, err := url.Parse("http://" + raw); err == nil && loopback(host.Hostname()) {
			scheme = "http://"
		}
		raw = scheme + raw
	}
	u, err := url.Parse(raw)
	if err != nil || strings.HasSuffix(u.Host, ":") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, notice("Enter an address such as https://chaski.example.com")
	}
	if u.Scheme != "https" && !loopback(u.Hostname()) {
		return nil, notice("Use an https:// address. Plain http:// only works for this computer.")
	}
	u.Path = ""
	return u, nil
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := open(ctx); err != nil {
		log.Print(err)
		_, _ = dialog(ctx, "info", err.Error())
	}
}

// open shows the welcome screen, and then the chosen Chaski in the same window.
func open(ctx context.Context) error {
	browser := browserPath()
	if browser == "" {
		return notice("Chaski needs Google Chrome, Chromium, or Microsoft Edge to show its window. Install one of them, then open Chaski again.")
	}
	profile, err := os.MkdirTemp(profileRoot(browser), "chaski-client-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profile)
	screen, err := newWelcome(ctx)
	if err != nil {
		return err
	}
	defer screen.close()

	browserCtx, cancelBrowser := context.WithCancel(ctx)
	window := exec.CommandContext(browserCtx, browser, "--app="+screen.address(), "--user-data-dir="+profile, "--window-size=1200,820", "--no-first-run", "--no-default-browser-check", "--disable-background-mode")
	if err := window.Start(); err != nil {
		cancelBrowser()
		return err
	}
	closed := make(chan struct{})
	go func() { _ = window.Wait(); close(closed) }()
	defer func() { cancelBrowser(); <-closed }()

	var chosen connection
	select {
	case chosen = <-screen.chosen:
	case <-closed:
		return nil
	case <-ctx.Done():
		return nil
	}
	screen.close() // the server's own pages have no business here
	link := device.New(chosen.conn)
	name, _ := os.Hostname()
	finished := make(chan struct{})
	go func() { defer close(finished); serve(ctx, link, chosen.origin, name, dialog) }()
	control, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-link.Done; cancel() }()
	_, _ = dialog(control, "info", "Connected to "+chosen.origin+" as "+name+". Close this dialog to disconnect computer access.")
	chosen.conn.Close()
	<-finished
	return nil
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
