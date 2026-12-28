package mcp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"

	"chaski/internal/config"
	"chaski/internal/procs"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func dial(ctx context.Context, s Server, dir string) (*sdk.ClientSession, []*sdk.Tool, error) {
	var transport sdk.Transport
	var local *exec.Cmd
	if s.URL != "" {
		client := &http.Client{Transport: headerTransport{s}}
		if s.plugin {
			client.CheckRedirect = sameHost
		}
		transport = &sdk.StreamableClientTransport{Endpoint: s.expand(s.URL, config.Getenv), HTTPClient: client}
	} else {
		cmd := exec.Command(s.Command, s.Args...)
		cmd.Dir = dir
		cmd.Env = os.Environ()
		for k, v := range s.Env {
			cmd.Env = append(cmd.Env, k+"="+os.Expand(v, config.Getenv))
		}
		// Its own group, so Ctrl+C in a terminal reaches only Chaski, which then closes the server properly.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		// Closing waits this long up to three times: for the server to end, after SIGTERM, and after SIGKILL.
		transport = &pgidTransport{
			inner: &sdk.CommandTransport{Command: cmd, TerminateDuration: time.Second},
			cmd:   cmd,
		}
		local = cmd
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "chaski", Version: "0.1.0"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return nil, nil, err
	}
	if local != nil {
		untrack := procs.Track(local)
		go func() { _ = session.Wait(); untrack() }()
	}
	var listed []*sdk.Tool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			_ = session.Close()
			return nil, nil, fmt.Errorf("list tools: %w", err)
		}
		listed = append(listed, tool)
	}
	return session, listed, nil
}

type pgidTransport struct {
	inner sdk.Transport
	cmd   *exec.Cmd
}

func (t *pgidTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &pgidConn{Connection: conn, cmd: t.cmd}, nil
}

type pgidConn struct {
	sdk.Connection
	cmd *exec.Cmd
}

func (c *pgidConn) Close() error {
	err := c.Connection.Close()
	if c.cmd != nil && c.cmd.Process != nil && c.cmd.Process.Pid > 0 {
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	}
	return err
}

type headerTransport struct{ server Server }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.server.Headers {
		r.Header.Set(k, h.server.expand(v, config.Getenv))
	}
	return http.DefaultTransport.RoundTrip(r)
}
