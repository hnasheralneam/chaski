package mcp

import (
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"time"
)

// retryPlugins is how long a plugin's server that could not be reached is left alone before the next try. Such servers
// often run next to Chaski and start later.
var retryPlugins = 30 * time.Second

// retryServers is the same for a server in mcp.json. Trying one can mean starting a program, so it is done less often.
var retryServers = 5 * time.Minute

// PluginServer describes the web server a plugin asks for. Its values are final: ${NAME} is not looked up again.
func PluginServer(url string, headers map[string]string) Server {
	return Server{URL: url, Headers: headers, plugin: true}
}

// SyncPlugins connects to the servers that PluginServers now returns and drops the plugin servers that are no longer in
// it. A server in mcp.json keeps its name; the plugin's server then stays off.
func (m *Manager) SyncPlugins() {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	if m.PluginServers == nil {
		return
	}
	want := m.PluginServers()
	m.mu.Lock()
	m.wanted = want
	var drop []*conn
	for name, c := range m.conns {
		if s, ok := want[name]; c.server.plugin && (!ok || !reflect.DeepEqual(s, c.server)) {
			delete(m.conns, name)
			drop = append(drop, c)
		}
	}
	var add []string
	for name := range want {
		if m.conns[name] == nil {
			add = append(add, name)
		}
	}
	m.mu.Unlock()
	for _, c := range drop {
		c.close()
	}
	for _, name := range add {
		m.connect(name, want[name])
	}
}

// PluginState describes a plugin's server: its state, as in Status, or why it is not running.
func (m *Manager) PluginState(name string) (state, problem string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conns[name]
	switch {
	case c == nil:
		return "", ""
	case !c.server.plugin:
		return "failed", "mcp.json already has a server named " + name + ". Rename or remove that one to use the plugin's."
	case c.err != nil:
		return c.state, c.err.Error()
	}
	return c.state, ""
}

// retry tries a failed server again later, unless something else has replaced it by then.
func (m *Manager) retry(name string, failed *conn, after time.Duration) {
	time.AfterFunc(after, func() {
		m.mu.Lock()
		current := m.conns[name] == failed
		m.mu.Unlock()
		if current && m.ctx.Err() == nil {
			m.connect(name, failed.server)
		}
	})
}

// sameHost keeps a plugin's headers from following a redirect to an address nobody approved.
func sameHost(r *http.Request, via []*http.Request) error {
	if from := via[0].URL; r.URL.Host != from.Host || r.URL.Scheme != from.Scheme {
		return errors.New("the server redirects to another address: " + (&url.URL{Scheme: r.URL.Scheme, Host: r.URL.Host}).String())
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}
