package api

import (
	"bufio"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"chaski/internal/logs"

	"github.com/google/uuid"
)

func captureServerLog(t *testing.T) (*logs.Log, string) {
	t.Helper()
	l, err := logs.Open(t.TempDir(), func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	previous := log.Writer()
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(previous) })
	_, path := l.Problems()
	return l, path
}

func readLogFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRequestIDHelperWithoutMiddleware(t *testing.T) {
	if got := requestIDFromContext(context.Background()); got != "" {
		t.Fatalf("requestIDFromContext = %q", got)
	}
}

func TestRequestLoggingRequestID(t *testing.T) {
	captureServerLog(t)
	s := &Server{}
	run := func(incoming string) (responseID, contextID, requestID string) {
		t.Helper()
		handler := s.withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			contextID = requestIDFromContext(r.Context())
			requestID = r.Header.Get("X-Request-ID")
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
		if incoming != "" {
			req.Header.Set("X-Request-ID", incoming)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Header().Get("X-Request-ID"), contextID, requestID
	}

	responseID, contextID, requestID := run("")
	if _, err := uuid.Parse(responseID); err != nil {
		t.Fatalf("generated ID %q is not a UUID: %v", responseID, err)
	}
	if contextID != responseID || requestID != responseID {
		t.Fatalf("generated ID %q, context %q, header %q differ", responseID, contextID, requestID)
	}

	for _, valid := range []string{"client-req_1.2:3", strings.Repeat("a", maxRequestIDLength)} {
		responseID, contextID, requestID = run(valid)
		if responseID != valid || contextID != valid || requestID != valid {
			t.Errorf("valid ID %q: response %q, context %q, header %q", valid, responseID, contextID, requestID)
		}
	}

	for _, invalid := range []string{strings.Repeat("a", maxRequestIDLength+1), "has space", "line\nbreak", "semi;colon", "quote\"x"} {
		responseID, contextID, requestID = run(invalid)
		if _, err := uuid.Parse(responseID); err != nil || responseID == invalid {
			t.Errorf("invalid ID %q was not replaced by a UUID: %q", invalid, responseID)
		}
		if contextID != responseID || requestID != responseID {
			t.Errorf("invalid ID %q: response %q, context %q, header %q differ", invalid, responseID, contextID, requestID)
		}
	}
}

func TestRequestLoggingAccessLog(t *testing.T) {
	t.Run("success is info", func(t *testing.T) {
		l, path := captureServerLog(t)
		handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "created")
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/sessions?token=query-secret", nil)
		req.RemoteAddr = "203.0.113.9:5555"
		req.Header.Set("X-Request-ID", "req-123")
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		raw := readLogFile(t, path)
		for _, want := range []string{"info: request_id=req-123", "method=POST", `path="/api/sessions"`, "status=201", "duration_ms=", "bytes=7", "remote=203.0.113.9"} {
			if !strings.Contains(raw, want) {
				t.Errorf("log missing %q:\n%s", want, raw)
			}
		}
		for _, unwanted := range []string{"query-secret", "198.51.100.7"} {
			if strings.Contains(raw, unwanted) {
				t.Errorf("log contains %q:\n%s", unwanted, raw)
			}
		}
		if problems, _ := l.Problems(); len(problems) != 0 {
			t.Fatalf("info log should not become a problem: %+v", problems)
		}
	})

	t.Run("implicit status and bytes", func(t *testing.T) {
		_, path := captureServerLog(t)
		handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "ok")
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/ping", nil))
		raw := readLogFile(t, path)
		if !strings.Contains(raw, "status=200") || !strings.Contains(raw, "bytes=2") {
			t.Fatalf("log = %s", raw)
		}
	})

	t.Run("4xx is info", func(t *testing.T) {
		l, path := captureServerLog(t)
		handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/missing", nil))
		raw := readLogFile(t, path)
		if !strings.Contains(raw, "info: ") || !strings.Contains(raw, "status=404") {
			t.Fatalf("log = %s", raw)
		}
		if problems, _ := l.Problems(); len(problems) != 0 {
			t.Fatalf("4xx should not become a problem: %+v", problems)
		}
	})

	t.Run("5xx is a problem", func(t *testing.T) {
		l, path := captureServerLog(t)
		handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "down")
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/boom", nil)
		req.RemoteAddr = "192.0.2.20:9999"
		req.Header.Set("X-Request-ID", "boom-1")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		raw := readLogFile(t, path)
		if strings.Contains(raw, "info: ") {
			t.Fatalf("5xx must be a real error in the log: %s", raw)
		}
		for _, want := range []string{"request_id=boom-1", "status=503", `path="/api/boom"`, "remote=192.0.2.20", "bytes=4"} {
			if !strings.Contains(raw, want) {
				t.Errorf("log missing %q: %s", want, raw)
			}
		}
		problems, _ := l.Problems()
		if len(problems) != 1 || !strings.Contains(problems[0].Message, "request_id=boom-1") || !strings.Contains(problems[0].Message, "status=503") {
			t.Fatalf("problems = %+v", problems)
		}
	})

	t.Run("static assets are not logged", func(t *testing.T) {
		_, path := captureServerLog(t)
		handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Header().Get("X-Request-ID") == "" {
			t.Error("static response should still carry a request ID")
		}
		if raw := readLogFile(t, path); raw != "" {
			t.Fatalf("static asset was logged: %s", raw)
		}
	})
}

type hijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	server, client := net.Pipe()
	_ = client.Close()
	return server, bufio.NewReadWriter(bufio.NewReader(client), bufio.NewWriter(client)), nil
}

func TestRequestLoggingPreservesFlushAndHijack(t *testing.T) {
	_, path := captureServerLog(t)
	underlying := &hijackRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler := (&Server{}).withRequestLogging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("wrapped writer does not implement http.Flusher")
			return
		}
		flusher.Flush()
		if !underlying.Flushed {
			t.Error("Flush did not reach the underlying writer")
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("ResponseController.Flush: %v", err)
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("wrapped writer does not implement http.Hijacker")
			return
		}
		conn, brw, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("Hijack: %v", err)
			return
		}
		_ = conn.Close()
		if brw == nil {
			t.Error("Hijack returned a nil buffer")
		}
		if !underlying.hijacked {
			t.Error("Hijack did not reach the underlying writer")
		}
		unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok || unwrapper.Unwrap() != underlying {
			t.Error("Unwrap did not return the underlying writer")
		}
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/ws", nil)
	req.RemoteAddr = "127.0.0.1:4444"
	handler.ServeHTTP(underlying, req)
	if raw := readLogFile(t, path); !strings.Contains(raw, "status=101") || !strings.Contains(raw, `path="/api/ws"`) {
		t.Fatalf("log = %s", raw)
	}
}
