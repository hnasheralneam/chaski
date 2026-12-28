package api

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
)

func TestIPLimiterBurstRefillAndReset(t *testing.T) {
	l := newIPLimiter(60, 2) // one token per second, burst of two
	if !l.Allow("192.0.2.1") {
		t.Fatal("burst should allow the first request")
	}
	if !l.Allow("192.0.2.1") {
		t.Fatal("burst should allow the second request")
	}
	if l.Allow("192.0.2.1") {
		t.Fatal("third request within the burst should be limited")
	}
	l.buckets["192.0.2.1"].last = time.Now().Add(-2 * time.Second)
	if !l.Allow("192.0.2.1") {
		t.Fatal("refilled bucket should allow a request")
	}

	l.Reset("192.0.2.1")
	if !l.Allow("192.0.2.1") {
		t.Fatal("reset should allow the first request")
	}
	if !l.Allow("192.0.2.1") {
		t.Fatal("reset should allow the second request in the burst")
	}
}

func TestIPLimiterCapacityEvictsOldest(t *testing.T) {
	l := newIPLimiter(60, 1)
	l.maxKeys = 2
	if !l.Allow("old") || !l.Allow("new") {
		t.Fatal("keys should fit under the cap")
	}
	l.buckets["old"].last = time.Now().Add(-time.Hour)
	if !l.Allow("third") {
		t.Fatal("a full table should make room instead of refusing new keys")
	}
	if len(l.buckets) != 2 {
		t.Fatalf("buckets = %d, want 2", len(l.buckets))
	}
	if _, ok := l.buckets["old"]; ok {
		t.Fatal("the oldest bucket should have been evicted")
	}
}

func TestLoginRateLimit(t *testing.T) {
	prev := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(prev)

	s := &Server{
		cfg:          &config.Config{Server: config.ServerConfig{AuthToken: "secret"}},
		loginLimiter: newIPLimiter(60, 2),
	}
	attempt := func(ip, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"token":"`+token+`"}`))
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		s.handleAuthLogin(rec, req)
		return rec
	}

	if rec := attempt("192.0.2.10", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("first failed login = %d, want 401", rec.Code)
	}
	if rec := attempt("192.0.2.10", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("second failed login = %d, want 401", rec.Code)
	}
	rec := attempt("192.0.2.10", "secret")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("limited login = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("a limited login should tell the client when to retry")
	}
	if rec := attempt("192.0.2.11", "secret"); rec.Code != http.StatusOK {
		t.Fatalf("another address = %d, want 200", rec.Code)
	}

	// A successful sign-in clears the bucket so the user is not locked out afterwards.
	if rec := attempt("192.0.2.12", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("failed login = %d, want 401", rec.Code)
	}
	if rec := attempt("192.0.2.12", "secret"); rec.Code != http.StatusOK {
		t.Fatalf("sign-in after one failure = %d, want 200", rec.Code)
	}
	if rec := attempt("192.0.2.12", "secret"); rec.Code != http.StatusOK {
		t.Fatalf("sign-in after reset = %d, want 200", rec.Code)
	}
}
