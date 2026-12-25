package mcp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"syscall"

	"chaski/internal/config"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func dial(ctx context.Context, s Server, dir string) (*sdk.ClientSession, []*sdk.Tool, error) {
	var transport sdk.Transport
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
		transport = &sdk.CommandTransport{Command: cmd}
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "chaski", Version: "0.1.0"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return nil, nil, err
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

type headerTransport struct{ server Server }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.server.Headers {
		r.Header.Set(k, h.server.expand(v, config.Getenv))
	}
	return http.DefaultTransport.RoundTrip(r)
}
