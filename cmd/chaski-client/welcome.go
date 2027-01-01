package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed welcome.html
var welcomePage []byte

const (
	welcomeCookie = "chaski_welcome"
	welcomePolicy = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// connection is an open connection to the Chaski the user chose.
type connection struct {
	conn   *websocket.Conn
	origin string
	token  string
}

// pairInvite is parsed from a chaski://pair?server=...&code=... URI.
type pairInvite struct {
	URL  string `json:"url"`
	Code string `json:"code"`
}

func parsePairURI(raw string) *pairInvite {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "chaski") {
		return nil
	}
	q := u.Query()
	server := strings.TrimSpace(q.Get("server"))
	code := strings.TrimSpace(q.Get("code"))
	if server == "" || code == "" {
		return nil
	}
	return &pairInvite{URL: server, Code: code}
}

// remembered is kept between launches. Tokens are stored in the OS keyring.
type remembered struct {
	Choice         string              `json:"choice"` // server or local
	URL            string              `json:"url,omitempty"`
	ClientID       string              `json:"client_id,omitempty"`
	TrustedServers map[string]bool     `json:"trusted_servers,omitempty"`
	SharedFolders  map[string][]string `json:"shared_folders,omitempty"`
}

func getSharedFolders(origin string) []string {
	r := recall()
	if r.SharedFolders == nil {
		return nil
	}
	return r.SharedFolders[origin]
}

func setSharedFolders(origin string, paths []string) {
	r := recall()
	if r.SharedFolders == nil {
		r.SharedFolders = map[string][]string{}
	}
	if len(paths) == 0 {
		delete(r.SharedFolders, origin)
	} else {
		r.SharedFolders[origin] = paths
	}
	r.save()
}

func (r remembered) isTrusted(origin string) bool {
	return r.TrustedServers != nil && r.TrustedServers[origin]
}

func ensureClientID() string {
	r := recall()
	if r.ClientID != "" {
		return r.ClientID
	}
	r.ClientID = rand.Text()
	r.save()
	return r.ClientID
}

func setServerTrusted(origin string, trusted bool) {
	r := recall()
	if r.TrustedServers == nil {
		r.TrustedServers = map[string]bool{}
	}
	if trusted {
		r.TrustedServers[origin] = true
	} else {
		delete(r.TrustedServers, origin)
	}
	r.save()
}

func rememberedPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "chaski-client", "settings.json")
}

func recall() (r remembered) {
	raw, err := os.ReadFile(rememberedPath())
	if err != nil || json.Unmarshal(raw, &r) != nil {
		return remembered{}
	}
	return r
}

func (r remembered) save() {
	path := rememberedPath()
	raw, err := json.Marshal(r)
	if path == "" || err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0o600) // only a convenience
}

// welcome serves the first screen to the app's own window, and to nothing else on this computer.
type welcome struct {
	ctx      context.Context
	listener net.Listener
	server   *http.Server
	chosen   chan connection

	mu         sync.Mutex
	key        string // opens the page once, since other users can see it among the arguments of the browser
	secret     string // the cookie the key is exchanged for
	busy       bool   // a connection is being made, or was
	installing bool
	problem    string // why the last installation failed
	installed  bool   // the last installation finished
	invite     *pairInvite
	updater    *updateManager
}

func newWelcome(ctx context.Context) (*welcome, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	w := &welcome{ctx: ctx, listener: listener, chosen: make(chan connection, 1), key: rand.Text(), secret: rand.Text()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", w.page)
	mux.HandleFunc("GET /state", w.state)
	mux.HandleFunc("POST /connect", w.connect)
	mux.HandleFunc("POST /pair", w.pair)
	mux.HandleFunc("POST /local", w.local)
	mux.HandleFunc("POST /install", w.install)
	mux.HandleFunc("POST /update", w.applyUpdate)
	mux.HandleFunc("POST /update/skip", w.skipUpdate)
	w.server = &http.Server{Handler: w.guard(mux), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = w.server.Serve(listener) }()
	return w, nil
}

func (w *welcome) origin() string  { return "http://" + w.listener.Addr().String() }
func (w *welcome) address() string { return w.origin() + "/?key=" + w.key }

// close lets an answer on its way out arrive.
func (w *welcome) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if w.server.Shutdown(ctx) != nil {
		_ = w.server.Close()
	}
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (w *welcome) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h := rw.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", welcomePolicy)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		// The host is checked against names that others point at this address.
		if r.Host != w.listener.Addr().String() || (r.Method != http.MethodGet && r.Header.Get("Origin") != w.origin()) {
			http.Error(rw, "forbidden", http.StatusForbidden)
			return
		}
		if key := r.URL.Query().Get("key"); key != "" && r.URL.Path == "/" {
			w.mu.Lock()
			ok := w.key != "" && same(key, w.key)
			if ok {
				w.key = ""
			}
			w.mu.Unlock()
			if ok {
				http.SetCookie(rw, &http.Cookie{Name: welcomeCookie, Value: w.secret, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				http.Redirect(rw, r, "/", http.StatusSeeOther)
				return
			}
		}
		if c, err := r.Cookie(welcomeCookie); err != nil || !same(c.Value, w.secret) {
			http.Error(rw, "Open Chaski again.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *welcome) page(rw http.ResponseWriter, _ *http.Request) {
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = rw.Write(welcomePage)
}

func reply(rw http.ResponseWriter, v any) {
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(v)
}

// answer is what the page gets for a choice: where to go, or what is wrong and with which field.
type answer struct {
	Go    string `json:"go,omitempty"`
	Error string `json:"error,omitempty"`
	Field string `json:"field,omitempty"`
	URL   string `json:"url,omitempty"` // the address that was tried
}

func (w *welcome) state(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	installing, installed, problem, invite := w.installing, w.installed, w.problem, w.invite
	w.mu.Unlock()
	last := recall()
	hasToken := last.Choice == "server" && loadToken(r.Context(), last.URL) != ""
	out := map[string]any{"os": runtime.GOOS, "version": version, "last": last, "hasToken": hasToken, "missing": missing(), "installing": installing, "installed": installed, "problem": problem}
	if w.updater != nil {
		if u := w.updater.view(); u != nil {
			out["update"] = u
		}
	}
	if invite != nil {
		out["invite"] = invite
	}
	if !installing {
		if found := findInstallation(r.Context()); found != nil {
			out["local"] = found.dir
		} else if b := installBlocker(r.Context()); b != nil {
			out["blocker"] = b
		}
	}
	reply(rw, out)
}

func (w *welcome) pair(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string `json:"url"`
		Code string `json:"code"`
	}
	if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 16<<10)).Decode(&in) != nil {
		http.Error(rw, "invalid request", http.StatusBadRequest)
		return
	}
	u, err := endpoint(in.URL)
	if err != nil {
		reply(rw, answer{Error: err.Error(), Field: "url"})
		return
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		reply(rw, answer{Error: "Enter the pairing code.", Field: "code"})
		return
	}
	token, err := exchangePairCode(r.Context(), u, code)
	if err != nil {
		reply(rw, answer{Error: err.Error(), Field: "code", URL: u.String()})
		return
	}
	// Clear one-shot invite once consumed.
	w.mu.Lock()
	w.invite = nil
	w.mu.Unlock()
	w.finish(rw, r, u, token, remembered{Choice: "server", URL: u.String()}, false)
}

func exchangePairCode(ctx context.Context, u *url.URL, code string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]string{"code": code})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+"/api/devices/pair/exchange", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", notice("Could not reach " + u.Host + ". Check the address, and that Chaski is running.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", notice("That pairing code is invalid or expired. Generate a new one in Chaski.")
	}
	var out struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&out) != nil || out.Token == "" {
		return "", notice(u.Host + " did not return a valid pairing response.")
	}
	return out.Token, nil
}

func (w *welcome) connect(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		URL           string
		Token         string
		UseSavedToken bool `json:"useSavedToken"`
	}
	if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 64<<10)).Decode(&in) != nil {
		http.Error(rw, "invalid request", http.StatusBadRequest)
		return
	}
	u, err := endpoint(in.URL)
	if err != nil {
		reply(rw, answer{Error: err.Error(), Field: "url"})
		return
	}
	token := in.Token
	usedSaved := false
	if token == "" && in.UseSavedToken {
		token = loadToken(r.Context(), u.String())
		usedSaved = token != ""
	}
	if token == "" {
		reply(rw, answer{Error: "Enter the sign-in token.", Field: "token"})
		return
	}
	w.finish(rw, r, u, token, remembered{Choice: "server", URL: u.String()}, usedSaved)
}

func (w *welcome) local(rw http.ResponseWriter, r *http.Request) {
	found := findInstallation(r.Context())
	if found == nil {
		reply(rw, answer{Error: "Chaski was not found on this computer."})
		return
	}
	keepHostAwake(w.ctx)
	if err := found.wake(r.Context()); err != nil {
		reply(rw, answer{Error: err.Error()})
		return
	}
	u, err := endpoint(found.address)
	if err != nil {
		reply(rw, answer{Error: err.Error()})
		return
	}
	w.finish(rw, r, u, found.token, remembered{Choice: "local", URL: u.String()}, false)
}

// finish connects, and sends the window on to Chaski, signed in.
func (w *welcome) finish(rw http.ResponseWriter, r *http.Request, u *url.URL, token string, keep remembered, usedSaved bool) {
	if problem := missing(); problem != "" {
		reply(rw, answer{Error: problem})
		return
	}
	w.mu.Lock()
	busy := w.busy
	w.busy = true
	w.mu.Unlock()
	if busy {
		reply(rw, answer{Error: "Chaski is already connecting."})
		return
	}
	conn, field, err := dial(r.Context(), u, token)
	if err != nil {
		if usedSaved && field == "token" {
			deleteToken(r.Context(), u.String())
		}
		w.mu.Lock()
		w.busy = false
		w.mu.Unlock()
		reply(rw, answer{Error: err.Error(), Field: field, URL: u.String()})
		return
	}
	// Preserve client ID, trusted servers, and shared folders when updating last choice.
	prev := recall()
	keep.ClientID = prev.ClientID
	keep.TrustedServers = prev.TrustedServers
	keep.SharedFolders = prev.SharedFolders
	keep.save()
	if keep.Choice == "server" {
		saveToken(r.Context(), u.String(), token)
	}
	// The part after # stays in the browser. Chaski's page takes it out of the address and signs in with it.
	reply(rw, answer{Go: u.String() + "/#sign-in=" + url.QueryEscape(token)})
	w.chosen <- connection{conn, u.String(), token}
}

func (w *welcome) install(rw http.ResponseWriter, _ *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.installing {
		w.installing, w.installed, w.problem = true, false, ""
		go func() {
			err := install(w.ctx)
			w.mu.Lock()
			defer w.mu.Unlock()
			w.installing, w.installed = false, err == nil
			if err != nil {
				w.problem = err.Error()
			}
		}()
	}
	reply(rw, answer{})
}

func (w *welcome) applyUpdate(rw http.ResponseWriter, _ *http.Request) {
	if w.updater == nil {
		reply(rw, answer{Error: "Updates are not available."})
		return
	}
	if err := w.updater.startApply(w.ctx); err != nil {
		reply(rw, answer{Error: err.Error()})
		return
	}
	reply(rw, map[string]any{"update": w.updater.view()})
}

func (w *welcome) skipUpdate(rw http.ResponseWriter, _ *http.Request) {
	if w.updater != nil {
		w.updater.skip()
	}
	reply(rw, map[string]any{})
}

// status asks a server whether it is Chaski, and whether it wants a token.
func status(ctx context.Context, u *url.URL) (required bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+"/api/auth/status", nil)
	if err != nil {
		return false, err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false, notice("Could not reach " + u.Host + ". Check the address, and that Chaski is running.")
	}
	defer resp.Body.Close()
	var body struct{ Required *bool }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body) != nil || body.Required == nil {
		return false, notice(u.Host + " answers, but not as a Chaski server. Check the address.")
	}
	return *body.Required, nil
}

// dial connects this computer to a server. With an error comes the field that is wrong.
func dial(ctx context.Context, u *url.URL, token string) (*websocket.Conn, string, error) {
	required, err := status(ctx, u)
	if err != nil {
		return nil, "url", err
	}
	if !required {
		return nil, "", notice("This Chaski has no access token, so it cannot reach computers. Set one in its Settings under System.")
	}
	ws := *u
	ws.Scheme = map[string]string{"http": "ws", "https": "wss"}[u.Scheme]
	ws.Path = "/api/devices/connect"
	name, _ := os.Hostname()
	clientID := ensureClientID()
	q := url.Values{
		"name":       {name + " · " + runtime.GOOS},
		"client_id":  {clientID},
		"auto_grant": {"1"},
		"folders":    {"1"},
	}
	if recall().isTrusted(u.String()) {
		q.Set("trusted", "1")
	}
	ws.RawQuery = q.Encode()
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, response, err := dialer.DialContext(ctx, ws.String(), http.Header{"Authorization": {"Bearer " + token}})
	switch {
	case err == nil:
		return conn, "", nil
	case response != nil && (response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusUnauthorized):
		return nil, "token", notice("That token is not correct.")
	case response != nil && response.StatusCode == http.StatusNotFound:
		return nil, "", notice("This Chaski is too old to use your computer. Upgrade it, then try again.")
	}
	return nil, "", notice("Could not connect this computer to " + u.Host + ". Try again.")
}
