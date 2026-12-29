package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// fakeChaski accepts one token.
func fakeChaski(t *testing.T, required bool) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/status", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]bool{"required": required})
	})
	mux.HandleFunc("GET /api/devices/connect", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer right&token" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		var up websocket.Upgrader
		if conn, err := up.Upgrade(w, r, nil); err == nil {
			t.Cleanup(func() { conn.Close() })
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// open starts a welcome screen in a home of its own, and a browser that has opened it.
func openWelcome(t *testing.T) (*welcome, *http.Client) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "USERPROFILE"} {
		t.Setenv(key, home)
	}
	if runtime.GOOS == "linux" { // approval needs it
		if err := os.WriteFile(filepath.Join(home, "zenity"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	w, err := newWelcome(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(w.address())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Where is your Chaski?") {
		t.Fatalf("page: %d %s", resp.StatusCode, body)
	}
	return w, client
}

func choose(t *testing.T, w *welcome, client *http.Client, path, origin, body string) (int, answer) {
	req, _ := http.NewRequest(http.MethodPost, w.origin()+path, strings.NewReader(body))
	req.Header.Set("Origin", origin)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var a answer
	_ = json.NewDecoder(resp.Body).Decode(&a)
	return resp.StatusCode, a
}

func TestWelcomeIsPrivate(t *testing.T) {
	w, client := openWelcome(t)
	stranger := &http.Client{}
	for _, address := range []string{w.origin() + "/", w.origin() + "/state", w.address(), w.origin() + "/?key=wrong"} {
		resp, err := stranger.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", address, resp.StatusCode)
		}
	}
	for _, origin := range []string{"", "https://evil.example", "null"} {
		if code, _ := choose(t, w, client, "/install", origin, "{}"); code != http.StatusForbidden {
			t.Errorf("origin %q: %d", origin, code)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, w.origin()+"/state", nil)
	req.Host = "evil.example"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign host: %d", resp.StatusCode)
	}
}

func TestConnectToServer(t *testing.T) {
	w, client := openWelcome(t)
	srv := fakeChaski(t, true)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	post := func(address, token string) answer {
		body, _ := json.Marshal(map[string]string{"url": address, "token": token})
		_, a := choose(t, w, client, "/connect", w.origin(), string(body))
		return a
	}
	for _, c := range []struct{ address, token, field, says string }{
		{"http://example.com", "x", "url", "https"},
		{srv.URL, "", "token", "Enter"},
		{srv.URL, "wrong", "token", "not correct"},
		{other.URL, "x", "url", "not as a Chaski"},
		{fakeChaski(t, false).URL, "x", "", "no access token"},
	} {
		if a := post(c.address, c.token); a.Go != "" || a.Field != c.field || !strings.Contains(a.Error, c.says) {
			t.Errorf("%s with %q: %+v", c.address, c.token, a)
		}
	}
	if recall() != (remembered{}) {
		t.Error("remembered a failed attempt")
	}

	a := post(strings.TrimPrefix(srv.URL, "http://"), "right&token") // the scheme may be left out
	if a.Go != srv.URL+"/#sign-in="+url.QueryEscape("right&token") {
		t.Fatalf("answer: %+v", a)
	}
	chosen := <-w.chosen
	defer chosen.conn.Close()
	if chosen.origin != srv.URL || recall() != (remembered{Choice: "server", URL: srv.URL}) {
		t.Fatalf("chosen %q, remembered %+v", chosen.origin, recall())
	}
	raw, err := os.ReadFile(rememberedPath())
	if err != nil || strings.Contains(string(raw), "right") {
		t.Fatalf("settings: %s, %v", raw, err)
	}
	if a := post(srv.URL, "right&token"); a.Go != "" {
		t.Error("connected twice")
	}
}
