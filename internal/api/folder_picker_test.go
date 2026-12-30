package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestIsLocalDesktopRequest(t *testing.T) {
	tests := []struct {
		name   string
		remote string
		host   string
		header map[string]string
		want   bool
	}{
		{"localhost ipv4", "127.0.0.1:54321", "localhost:8085", nil, true},
		{"loopback ip", "127.0.0.1:54321", "127.0.0.1:8085", nil, true},
		{"loopback ipv6", "[::1]:54321", "[::1]:8085", nil, true},
		{"remote client", "203.0.113.10:54321", "localhost:8085", nil, false},
		{"lan client", "192.168.1.20:54321", "192.168.1.10:8085", nil, false},
		{"public host", "127.0.0.1:54321", "chaski.example.com", nil, false},
		{"x-forwarded-for", "127.0.0.1:54321", "localhost:8085", map[string]string{"X-Forwarded-For": "203.0.113.10"}, false},
		{"x-forwarded-host", "127.0.0.1:54321", "localhost:8085", map[string]string{"X-Forwarded-Host": "chaski.example.com"}, false},
		{"forwarded", "127.0.0.1:54321", "localhost:8085", map[string]string{"Forwarded": "for=203.0.113.10"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/folders/pick", nil)
			r.RemoteAddr = tc.remote
			r.Host = tc.host
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			if got := isLocalDesktopRequest(r); got != tc.want {
				t.Errorf("isLocalDesktopRequest() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHandlePickFolder(t *testing.T) {
	orig := pickNativeFolder
	t.Cleanup(func() { pickNativeFolder = orig })

	s := &Server{}
	dir := t.TempDir()

	call := func(remote, host string, body any, headers map[string]string) pickFolderResponse {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(http.MethodPost, "/api/folders/pick", &buf)
		r.RemoteAddr = remote
		r.Host = host
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.handlePickFolder(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var out pickFolderResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	t.Run("non-local skips native picker", func(t *testing.T) {
		called := false
		pickNativeFolder = func(context.Context, string) (string, bool, error) {
			called = true
			return dir, false, nil
		}
		res := call("203.0.113.5:1234", "localhost:8085", pickFolderRequest{Initial: dir}, nil)
		if called {
			t.Error("expected native picker not to be called for non-local request")
		}
		if res.Available {
			t.Errorf("Available = true, want false")
		}
	})

	t.Run("returns chosen folder", func(t *testing.T) {
		var gotInitial string
		pickNativeFolder = func(_ context.Context, initial string) (string, bool, error) {
			gotInitial = initial
			return dir + "/", false, nil
		}
		res := call("127.0.0.1:1234", "localhost:8085", pickFolderRequest{Initial: dir}, nil)
		if gotInitial != dir {
			t.Errorf("initial = %q, want %q", gotInitial, dir)
		}
		if !res.Available || res.Cancelled || res.Path != filepath.Clean(dir) {
			t.Errorf("got %+v, want available path %q", res, filepath.Clean(dir))
		}
	})

	t.Run("returns cancelled", func(t *testing.T) {
		pickNativeFolder = func(context.Context, string) (string, bool, error) {
			return "", true, nil
		}
		res := call("127.0.0.1:1234", "localhost:8085", pickFolderRequest{Initial: dir}, nil)
		if !res.Available || !res.Cancelled || res.Path != "" {
			t.Errorf("got %+v, want available+cancelled", res)
		}
	})

	t.Run("falls back on unavailable or error", func(t *testing.T) {
		for _, err := range []error{errNativePickerUnavailable, errors.New("boom")} {
			pickNativeFolder = func(context.Context, string) (string, bool, error) {
				return "", false, err
			}
			res := call("127.0.0.1:1234", "localhost:8085", pickFolderRequest{Initial: dir}, nil)
			if res.Available {
				t.Errorf("err=%v: Available = true, want false", err)
			}
		}
	})
}
