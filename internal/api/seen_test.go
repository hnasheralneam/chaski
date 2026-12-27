package api

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSeenGateWritesOncePerInterval(t *testing.T) {
	g := &seenGate{}
	now := time.Unix(1000, 0)
	g.now = func() time.Time { return now }
	id := uuid.New()
	if !g.allow(id) {
		t.Fatal("the first open was refused")
	}
	if g.allow(id) {
		t.Fatal("a second open within the interval was allowed")
	}
	now = now.Add(seenEvery + time.Second)
	if !g.allow(id) {
		t.Fatal("an open after the interval was refused")
	}
	if !g.allow(uuid.New()) {
		t.Fatal("another session was refused")
	}
	g.forget(id)
	if !g.allow(id) {
		t.Fatal("a forgotten mark was not retried")
	}
}

func TestSeenGateForgetsSessionsNotOpenedForAnHour(t *testing.T) {
	g := &seenGate{}
	now := time.Unix(1000, 0)
	g.now = func() time.Time { return now }
	old := uuid.New()
	g.allow(old)
	now = now.Add(2 * time.Hour)
	g.allow(uuid.New()) // the sweep runs, and old is past an hour
	g.mu.Lock()
	_, kept := g.last[old]
	g.mu.Unlock()
	if kept {
		t.Fatal("a session not opened for an hour stayed in the gate")
	}
}
