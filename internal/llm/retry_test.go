package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamChatFailures(t *testing.T) {
	ok := func(w http.ResponseWriter) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}
	status := func(code int, body string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { w.WriteHeader(code); fmt.Fprint(w, body) }
	}
	raw := func(s string) func(http.ResponseWriter) { return func(w http.ResponseWriter) { fmt.Fprint(w, s) } }
	partial := raw("data: {\"choices\":[{\"delta\":{\"content\":\"par\"}}]}\n\n")

	for _, tc := range []struct {
		name  string
		first func(http.ResponseWriter)
		calls int
		check func(*ChatResponse, error) bool
	}{
		{"gateway outage is retried", status(530, "error code: 1033"), 2, func(r *ChatResponse, err error) bool { return err == nil && r.Content == "hi" }},
		{"error inside the stream is retried", raw("data: {\"error\":{\"message\":\"busy\",\"code\":\"503\"}}\n\n"), 2, func(r *ChatResponse, err error) bool { return err == nil }},
		{"bad key is not retried", status(401, `{"error":{"message":"bad key"}}`), 1, func(_ *ChatResponse, err error) bool {
			var api *APIError
			return errors.As(err, &api) && api.Message == "bad key"
		}},
		{"overflow is recognized", status(400, "maximum context length is 10"), 1, func(_ *ChatResponse, err error) bool { return errors.Is(err, ErrContextOverflow) }},
		{"a cut stream is an error", partial, 1, func(_ *ChatResponse, err error) bool { return errors.Is(err, errStreamCut) }},
		{"a stream cut while thinking is retried", raw("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hmm\"}}]}\n\n"), 2, func(r *ChatResponse, err error) bool { return err == nil && r.Content == "hi" && r.Reasoning == "" }},
		{"output limit is reported", raw("data: {\"choices\":[{\"delta\":{\"content\":\"x\"},\"finish_reason\":\"length\"}]}\n\n"), 1, func(r *ChatResponse, err error) bool { return err == nil && r.Truncated }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls++; calls == 1 {
					tc.first(w)
				} else {
					ok(w)
				}
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "")
			c.retryDelays = []time.Duration{time.Millisecond}
			c.busyDelays = c.retryDelays
			resp, err := c.StreamChat(context.Background(), ChatRequest{Model: "m"}, nil)
			if !tc.check(resp, err) || calls != tc.calls {
				t.Fatalf("calls=%d resp=%+v err=%v", calls, resp, err)
			}
		})
	}
}

func TestRateLimitsAreRetriedLonger(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.Error(w, "busy", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	c.retryDelays, c.busyDelays = nil, []time.Duration{1, 1, 1}
	if _, err := c.StreamChat(context.Background(), ChatRequest{Model: "m"}, nil); err == nil || calls != 4 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestFallbackShortensTheWait(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.Error(w, "busy", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	c.retryDelays, c.busyDelays = []time.Duration{1}, []time.Duration{1, 1, 1}
	if _, err := c.StreamChat(context.Background(), ChatRequest{Model: "m", HasFallback: true}, nil); err == nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestStreamChatStall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server notices a disconnect only after the body is read
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	c.retryDelays, c.stallTimeout = nil, 30*time.Millisecond
	if _, err := c.StreamChat(context.Background(), ChatRequest{Model: "m"}, nil); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("want a stall error, got %v", err)
	}
}

func TestExplain(t *testing.T) {
	dial := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	for want, err := range map[string]error{
		"offline":      connError{dial},
		"dropped":      connError{errors.New("remote error: tls: bad record MAC")},
		"busy":         &APIError{Status: 429},
		"gateway":      &APIError{Status: 502},
		"auth":         &APIError{Status: 401},
		"rejected":     &APIError{Status: 400},
		"context_full": fmt.Errorf("%w: too long", ErrContextOverflow),
		"stalled":      fmt.Errorf("%w: nothing arrived for 10m", errStalled),
		"failed":       errors.New("could not read an image"),
	} {
		if code, message := Explain(err); code != want || message == "" {
			t.Errorf("Explain(%v) = %s, want %s", err, code, want)
		}
	}
}
