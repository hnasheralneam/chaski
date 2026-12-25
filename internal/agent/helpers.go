package agent

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"
)

// helperSlots limits how many subagents and coding agents work at the same time. A gateway serves only a few requests
// at once; beyond that they would fail or slow each other down. Those over the limit wait in order.
type helperSlots struct {
	mu    sync.Mutex
	busy  int
	queue []*helperWait
	// started holds what ends each subagent, from before it waits for a slot until it is done.
	started map[uuid.UUID]context.CancelFunc
	// background counts the subagents each session has started and not heard back from.
	background map[uuid.UUID]int
	closed     bool
}

type helperWait struct{ ready chan struct{} }

// take waits for a slot. It reports false if ctx ended first.
func (h *helperSlots) take(ctx context.Context, limit func() int) (free func(), ok bool) {
	free = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.busy--
		h.grant(limit())
	}
	w := &helperWait{ready: make(chan struct{}, 1)}
	h.mu.Lock()
	if ctx.Err() != nil {
		h.mu.Unlock()
		return nil, false
	}
	h.queue = append(h.queue, w)
	h.grant(limit())
	h.mu.Unlock()
	select {
	case <-w.ready:
		return free, true
	case <-ctx.Done():
	}
	h.mu.Lock()
	i := slices.Index(h.queue, w)
	if i >= 0 {
		h.queue = slices.Delete(h.queue, i, i+1)
	}
	h.mu.Unlock()
	if i < 0 {
		free() // it was given at the same moment
	}
	return nil, false
}

// grant gives free slots to the first in the queue. The caller holds mu.
func (h *helperSlots) grant(limit int) {
	for h.busy < limit && len(h.queue) > 0 {
		h.busy++
		h.queue[0].ready <- struct{}{}
		h.queue = h.queue[1:]
	}
}

// start lets a subagent be ended by stop even while it waits, until done is called.
func (h *helperSlots) start(ctx context.Context, child uuid.UUID) (_ context.Context, done func()) {
	ctx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		cancel()
	}
	if h.started == nil {
		h.started = make(map[uuid.UUID]context.CancelFunc)
	}
	h.started[child] = cancel
	return ctx, func() {
		h.stop(child)
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.started, child)
	}
}

func (h *helperSlots) stop(child uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancel := h.started[child]; cancel != nil {
		cancel()
	}
}

// close ends the subagents that run or wait, and any that start later.
func (h *helperSlots) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, cancel := range h.started {
		cancel()
	}
}

// startBackground counts a background subagent of a session until done is called.
func (h *helperSlots) startBackground(parent uuid.UUID) (done func()) {
	add := func(n int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.background == nil {
			h.background = make(map[uuid.UUID]int)
		}
		if h.background[parent] += n; h.background[parent] == 0 {
			delete(h.background, parent)
		}
	}
	add(1)
	return func() { add(-1) }
}

func (h *helperSlots) inBackground(parent uuid.UUID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.background[parent] > 0
}

func (m *Manager) maxHelpers() int { return m.cfg.Settings().MaxSubagents }
