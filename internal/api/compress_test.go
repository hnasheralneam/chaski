package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompression(t *testing.T) {
	long := `{"text":"` + strings.Repeat("words and more words ", 500) + `"}`
	h := compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/long":
			w.Header().Set("Content-Type", "application/json")
			for i := 0; i < len(long); i += 2000 {
				_, _ = io.WriteString(w, long[i:min(i+2000, len(long))])
			}
		case "/short":
			writeJSON(w, http.StatusOK, map[string]int{"a": 1})
		case "/error":
			writeJSON(w, http.StatusTeapot, map[string]string{"error": long})
		case "/stream":
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = io.WriteString(w, long)
			_ = http.NewResponseController(w).Flush()
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", "2000")
			_, _ = w.Write(make([]byte, 2000))
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	get := func(path, from string, edit func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = from
		r.Header.Set("Accept-Encoding", "gzip, br")
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const phone, here = "192.168.1.9:5000", "127.0.0.1:5000"
	for range 3 { // writers are reused
		w := get("/long", phone, nil)
		zr, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(zr)
		if err != nil || string(raw) != long || w.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%d bytes, %v", len(raw), err)
		}
	}
	proxied := func(r *http.Request) { r.Header.Set("X-Forwarded-For", "100.1.1.1") }
	if get("/long", here, proxied).Header().Get("Content-Encoding") != "gzip" {
		t.Error("a proxy on this machine serves other machines")
	}
	for path, status := range map[string]int{"/short": 200, "/error": 418, "/stream": 200, "/image": 200, "/empty": 204} {
		if w := get(path, phone, nil); w.Code != status || w.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: %d %q", path, w.Code, w.Header().Get("Content-Encoding"))
		}
	}
	if w := get("/stream", phone, nil); !w.Flushed {
		t.Error("streamed answers must arrive as they are written")
	}
	plain := func(r *http.Request) { r.Header.Del("Accept-Encoding") }
	part := func(r *http.Request) { r.Header.Set("Range", "bytes=0-5") }
	for _, w := range []*httptest.ResponseRecorder{get("/long", here, nil), get("/long", phone, plain), get("/long", phone, part)} {
		if w.Body.String() != long {
			t.Error("this answer must stay as it is")
		}
	}
}

func TestDetailIsValidJSON(t *testing.T) {
	s := newSite(t, "")
	at := s.session()
	for range 2 {
		var d struct {
			Session struct{ ID string }
			Events  []struct{ Seq int }
		}
		raw := s.do("GET", at, "", 200)
		if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Session.ID == "" || d.Events == nil {
			t.Fatalf("%v: %s", err, raw)
		}
		s.do("POST", at+"/messages", `{"text":"<b>hi</b>"}`, 202)
		s.until(at, `"kind":"assistant/message"`)
		s.until(at, `"status":"idle"`)
	}
}
