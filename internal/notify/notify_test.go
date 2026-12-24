package notify

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chaski/internal/store"
	"chaski/internal/store/storetest"
)

func TestPushDeliveryAndExpiry(t *testing.T) {
	st, ctx := storetest.New(t), context.Background()
	s, err := New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := New(ctx, st); err != nil || again.PublicKey() != s.PublicKey() {
		t.Fatalf("the key pair must survive a restart: %v", err)
	}
	status := http.StatusCreated
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), s.PublicKey()) || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Urgency") != "high" {
			t.Errorf("headers = %v", r.Header)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	s.http = srv.Client()

	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	sub := store.PushSubscription{Endpoint: srv.URL, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(auth)}
	if err := s.Subscribe(ctx, sub); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ status, left int }{{http.StatusCreated, 1}, {http.StatusGone, 0}} {
		status = tc.status
		if err := s.push(ctx, sub, []byte(`{"title":"x"}`), true); err != nil {
			t.Fatal(err)
		}
		if subs, _ := st.PushSubscriptions(ctx); len(subs) != tc.left {
			t.Fatalf("status %d left %d subscriptions", tc.status, len(subs))
		}
	}
}
