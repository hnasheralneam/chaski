// Package mcp connects Chaski to Model Context Protocol servers and offers their tools to the agent.
package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/tools"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	connectTimeout = 45 * time.Second
	callTimeout    = 5 * time.Minute
	managedRetry   = 5 * time.Minute
	maxToolName    = 64 // the limit of OpenAI-compatible APIs
)

// Status describes one server to people.
type Status struct {
	Name    string   `json:"name"`
	Server  Server   `json:"server"`
	State   string   `json:"state"` // connecting, ready, failed, or disabled
	Error   string   `json:"error,omitempty"`
	Tools   []string `json:"tools"`
	Managed bool     `json:"managed,omitempty"` // shared by the organization; it can only be reconnected
}

type conn struct {
	server  Server
	state   string
	err     error
	started time.Time
	done    chan struct{}
	session *sdk.ClientSession
	cancel  context.CancelFunc
	specs   []config.ToolSpec
	remote  map[string]string // tool name in Chaski -> name on the server
}

type Manager struct {
	path  string
	dir   string
	blobs *blobs.Store
	ctx   context.Context

	fileMu sync.Mutex // held while mcp.json is changed

	mu     sync.Mutex
	conns  map[string]*conn
	wanted map[string]Server // what the plugins ask for, by plugin ID

	// PluginServers returns the servers of the plugins that are on and approved, by plugin ID.
	PluginServers func() map[string]Server
	// OnPluginState is called when the connection to a plugin's server changes.
	OnPluginState func()
	syncMu        sync.Mutex
}

// New prepares the servers listed at path. Local servers start in dir.
func New(ctx context.Context, path, dir string, bl *blobs.Store) *Manager {
	return &Manager{path: path, dir: dir, blobs: bl, ctx: ctx, conns: make(map[string]*conn)}
}

// Start connects to every enabled server in the background.
func (m *Manager) Start() error {
	servers, err := load(m.path)
	if err != nil {
		return err
	}
	for name, s := range servers {
		if err := s.validate(name); err != nil {
			log.Printf("mcp server %q: %v", name, err)
			continue
		}
		m.connect(name, s)
	}
	return nil
}

// connect replaces a server's connection and returns a channel closed once the attempt has ended.
func (m *Manager) connect(name string, s Server) <-chan struct{} {
	hideServerEnv(s)
	ctx, cancel := context.WithCancel(m.ctx)
	c := &conn{server: s, state: "connecting", cancel: cancel, started: time.Now()}
	if s.Disabled {
		c.state = "disabled"
	}
	done := make(chan struct{})
	c.done = done
	m.mu.Lock()
	old := m.conns[name]
	if s.plugin {
		// The plugin may have been turned off, or its name taken by a server of the user's, since the caller looked.
		if want, ok := m.wanted[name]; !ok || !reflect.DeepEqual(want, s) || old != nil && !old.server.plugin {
			m.mu.Unlock()
			cancel()
			close(done)
			return done
		}
		if old != nil && old.state == "failed" {
			c.state, c.err = old.state, old.err // until this try succeeds
		}
	}
	m.conns[name] = c
	m.mu.Unlock()
	old.close()
	if s.plugin && c.state != "failed" {
		defer m.pluginChanged()
	}
	if s.Disabled {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		timeout := time.AfterFunc(connectTimeout, cancel)
		session, listed, err := dial(ctx, s, m.dir)
		if !timeout.Stop() && err == nil {
			err = errors.New("timed out")
		}
		if err != nil && session != nil {
			_ = session.Close()
			session = nil
		}
		var specs []config.ToolSpec
		var remote map[string]string
		if err == nil {
			specs, remote = toolSpecs(name, listed)
		}
		news := s.plugin
		var problem error
		// Runs once the lock is free: the log asks for Secrets, which takes it.
		defer func() {
			if problem != nil {
				log.Printf("mcp server %q: %v", name, problem)
			}
			if news {
				m.pluginChanged()
			}
		}()
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			if ctx.Err() != nil {
				err = fmt.Errorf("no answer within %s: %w", connectTimeout, err)
			}
			known := c.err != nil && c.err.Error() == err.Error()
			c.state, c.err = "failed", err
			cancel()
			if m.conns[name] != c {
				return
			}
			news = news && !known
			if !known {
				problem = err
			}
			switch {
			case s.plugin:
				m.retry(name, c, retryPlugins)
			case !s.managed: // SyncManaged retries those
				m.retry(name, c, retryServers)
			}
			return
		}
		if m.conns[name] != c {
			go func() { _ = session.Close() }()
			return
		}
		c.session, c.state, c.err = session, "ready", nil
		c.specs, c.remote = specs, remote
		for i := range c.specs {
			c.specs[i].PluginID = c.pluginID(name)
		}
	}()
	return done
}

func (m *Manager) pluginChanged() {
	if m.OnPluginState != nil {
		m.OnPluginState()
	}
}

func (c *conn) close() {
	if c == nil {
		return
	}
	if c.session != nil {
		go func() { _ = c.session.Close(); c.cancel() }()
		return
	}
	c.cancel()
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func toolSpecs(server string, listed []*sdk.Tool) ([]config.ToolSpec, map[string]string) {
	var specs []config.ToolSpec
	remote := make(map[string]string)
	for _, t := range listed {
		name := toolPrefix + server + "__" + unsafeName.ReplaceAllString(t.Name, "_")
		name = name[:min(len(name), maxToolName)]
		params, err := config.CanonicalJSON(t.InputSchema)
		if _, dup := remote[name]; dup || err != nil {
			log.Printf("mcp server %q: skipped tool %q", server, t.Name)
			continue
		}
		remote[name] = t.Name
		specs = append(specs, config.ToolSpec{
			Name: name, Description: cmp.Or(t.Description, t.Title, t.Name), Parameters: params, Handler: "mcp",
			ReadOnly: t.Annotations != nil && t.Annotations.ReadOnlyHint,
		})
	}
	return specs, remote
}

func (m *Manager) find(tool string) (server string, c *conn, remote string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, c := range m.conns {
		if r, ok := c.remote[tool]; ok {
			return name, c, r
		}
	}
	return "", nil, ""
}

// Call runs a resolved call on its server, reconnecting once if the server has gone away. Sessions from before
// gateways call the server's tools directly.
func (m *Manager) Call(ctx context.Context, tool string, args json.RawMessage) (tools.Output, error) {
	if server, ok := gatewayServer(tool); ok {
		return m.describe(server, args)
	}
	name, c, remote := m.find(tool)
	if c == nil {
		return tools.Output{}, fmt.Errorf("the MCP server for %s is not connected", tool)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	params := &sdk.CallToolParams{Name: remote, Arguments: args}
	res, err := c.session.CallTool(ctx, params)
	if errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, sdk.ErrSessionMissing) {
		var wait <-chan struct{}
		m.mu.Lock()
		cur := m.conns[name]
		if cur != nil && cur != c && (cur.state == "connecting" || cur.state == "ready") {
			wait = cur.done
		}
		m.mu.Unlock()
		if wait == nil {
			wait = m.connect(name, c.server)
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return tools.Output{}, ctx.Err()
		}
		if _, c, remote = m.find(tool); c == nil {
			return tools.Output{}, fmt.Errorf("MCP server %s stopped and could not be started again", name)
		}
		params.Name = remote
		res, err = c.session.CallTool(ctx, params)
	}
	if err != nil {
		return tools.Output{}, err
	}
	return m.output(ctx, res)
}

func (m *Manager) output(ctx context.Context, res *sdk.CallToolResult) (tools.Output, error) {
	var out tools.Output
	var text []string
	for _, part := range res.Content {
		switch p := part.(type) {
		case *sdk.TextContent:
			text = append(text, p.Text)
		case *sdk.ImageContent:
			img, err := m.blobs.PutImage(ctx, p.Data, "image")
			if err != nil {
				text = append(text, "[image not shown: "+err.Error()+"]")
				continue
			}
			out.Images = append(out.Images, img)
		default:
			raw, _ := json.Marshal(p)
			text = append(text, string(raw))
		}
	}
	if len(text) == 0 && res.StructuredContent != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		text = append(text, string(raw))
	}
	out.Text = strings.Join(text, "\n")
	if res.IsError {
		return out, errors.New("the tool reported an error")
	}
	return out, nil
}

// List describes every server of mcp.json, with secrets hidden. Those of plugins are shown with their plugin.
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Status{}
	for name, c := range m.conns {
		if c.server.plugin {
			continue
		}
		st := Status{Name: name, Server: c.server, State: c.state, Tools: c.toolNames(), Managed: c.server.managed}
		st.Server.Env, st.Server.Headers = masked(c.server.Env), masked(c.server.Headers)
		if c.err != nil {
			st.Error = c.err.Error()
		}
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b Status) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// SetManaged replaces the servers shared by the organization. New ones are connected, and failed ones tried again
// after a while. A server of the user's own with the same name wins.
func (m *Manager) SetManaged(servers map[string]Server) {
	m.mu.Lock()
	var gone []*conn
	for name, c := range m.conns {
		if _, keep := servers[name]; c.server.managed && !keep {
			gone = append(gone, c)
			delete(m.conns, name)
		}
	}
	var connect []string
	for name := range servers {
		c := m.conns[name]
		if c == nil || c.server.managed && c.state == "failed" && time.Since(c.started) > managedRetry {
			connect = append(connect, name)
		}
	}
	m.mu.Unlock()
	for _, c := range gone {
		c.close()
	}
	for _, name := range connect {
		s := servers[name]
		s.managed = true
		m.connect(name, s)
	}
}

func (m *Manager) managedServer(name string) (Server, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.conns[name]; c != nil && c.server.managed {
		return c.server, true
	}
	return Server{}, false
}

// Save adds or replaces a server, writes mcp.json, and connects to it. A managed server is only connected again.
func (m *Manager) Save(name string, s Server) error {
	if managed, ok := m.managedServer(name); ok {
		<-m.connect(name, managed)
		return nil
	}
	if err := s.validate(name); err != nil {
		return err
	}
	err := m.change(func(servers map[string]Server) {
		unmask(s.Env, servers[name].Env)
		unmask(s.Headers, servers[name].Headers)
		servers[name] = s
	})
	if err != nil {
		return err
	}
	<-m.connect(name, s)
	return nil
}

// change rewrites mcp.json, one change at a time.
func (m *Manager) change(edit func(map[string]Server)) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	servers, err := load(m.path)
	if err != nil {
		return err
	}
	edit(servers)
	return save(m.path, servers)
}

func (m *Manager) Remove(name string) error {
	if _, ok := m.managedServer(name); ok {
		return errors.New("your organization shares this server; only an admin can remove it")
	}
	if err := m.change(func(servers map[string]Server) { delete(servers, name) }); err != nil {
		return err
	}
	m.mu.Lock()
	old := m.conns[name]
	if old != nil && old.server.plugin {
		m.mu.Unlock()
		return nil
	}
	delete(m.conns, name)
	m.mu.Unlock()
	old.close()
	m.SyncPlugins() // one may have waited for the name
	return nil
}

// Secrets returns the secret values configured for all MCP servers, for redaction.
// Turning a server off does not make its secrets public, so disabled and failed servers count too.
func (m *Manager) Secrets() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	add := func(s string) {
		if s != "" {
			out = append(out, s)
		}
	}
	expandAndCollect := func(s Server, raw string) string {
		return s.expand(raw, func(name string) string {
			v := config.Getenv(name)
			if config.IsSecretName(name) {
				add(v)
			}
			return v
		})
	}
	for _, c := range m.conns {
		_ = expandAndCollect(c.server, c.server.URL)
		for k, v := range c.server.Env {
			expanded := expandAndCollect(c.server, v)
			if config.IsSecretName(k) {
				add(expanded)
			}
		}
		for k, v := range c.server.Headers {
			expanded := expandAndCollect(c.server, v)
			if config.IsSecretName(k) || strings.Contains(strings.ToLower(k), "cookie") {
				add(expanded)
				if _, tok, ok := strings.Cut(strings.TrimSpace(expanded), " "); ok {
					add(strings.TrimSpace(tok))
				}
			}
		}
	}
	return out
}

// hideServerEnv takes secret-like ${VAR} references used by an MCP server out of the shared process environment.
func hideServerEnv(s Server) {
	hide := func(raw string) {
		_ = s.expand(raw, func(name string) string {
			if config.IsSecretName(name) {
				if v := config.Getenv(name); v != "" && !filepath.IsAbs(v) {
					config.HideEnv(name)
				}
			}
			return ""
		})
	}
	hide(s.URL)
	for _, v := range s.Env {
		hide(v)
	}
	for _, v := range s.Headers {
		hide(v)
	}
}

// Close ends every connection and local server.
func (m *Manager) Close() {
	m.mu.Lock()
	conns := m.conns
	m.conns = make(map[string]*conn)
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range conns {
		if c.session != nil {
			wg.Go(func() { _ = c.session.Close() })
		}
		defer c.cancel()
	}
	wg.Wait()
}
