// Package compaction keeps a session within its model's context. It first shortens old tool results, if that alone
// frees enough, and otherwise replaces everything the model has already answered with one checkpoint: a summary, the
// context and the request it was working with, and its newest messages as text. The originals stay in the log.
package compaction

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"

	"github.com/google/uuid"
)

const (
	// Shortening tool results must bring the conversation below this share of the threshold. With less, the next step
	// or two would compact again, and each time throws away the prompt cache.
	pruneTarget = 0.65
	// maxRecentTokens caps the recent messages of a checkpoint in models with a large context.
	maxRecentTokens = 32_768
	// minSpan is the least a checkpoint is worth writing for, in tokens.
	minSpan = 400
	// maxParts bounds how many summaries one compaction asks for when the history exceeds the model's context.
	maxParts = 12

	firstPause, longestPause = time.Minute, 30 * time.Minute
)

// errUnusable marks a summary that must not replace anything.
var errUnusable = errors.New("history is unchanged")

type Service struct {
	cfg   *config.Config
	store *store.Store
	llm   *llm.Client

	mu     sync.Mutex
	paused map[uuid.UUID]pause
}

// pause keeps a failing summary from being asked for again at every step.
type pause struct {
	model string
	fails int
	until time.Time
}

func New(cfg *config.Config, st *store.Store, client *llm.Client) *Service {
	return &Service{cfg: cfg, store: st, llm: client, paused: make(map[uuid.UUID]pause)}
}

// conversation is a session's surface with its size and limits.
type conversation struct {
	sess    *store.Session
	model   config.ModelConfig
	events  []store.Event
	entries []store.SurfaceEntry
	total   int     // tokens of the next request
	header  int     // tokens of the prompt and tools
	scale   float64 // real tokens per estimated one, at least 1
	limit   int     // where compaction starts
	recent  int     // most tokens of recent messages in a checkpoint
}

func (s *Service) load(ctx context.Context, sess *store.Session) (*conversation, error) {
	events, err := s.store.LiveEvents(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	return s.loadFromEvents(sess, events, store.BuildSurface(events))
}

func (s *Service) loadFromEvents(sess *store.Session, events []store.Event, surface *store.Surface) (*conversation, error) {
	_, model, err := s.cfg.SessionModel(sess.ModelAlias)
	if err != nil {
		return nil, err
	}
	c := &conversation{sess: sess, model: model, events: store.ActiveEvents(events), entries: surface.Entries, header: HeaderTokens(sess.RequestHeader)}
	stats := Measure(events, surface, c.header)
	c.total = stats.TotalTokens
	c.scale = max(1, float64(c.total)/float64(max(1, c.header+stats.SurfaceTokens)))
	set := s.cfg.Settings()
	c.limit = int(float64(model.ContextWindow) * set.Threshold)
	c.recent = min(maxRecentTokens, int(float64(model.ContextWindow)*set.KeepRecent))
	return c, nil
}

// MaybeCompact compacts a conversation that has reached the threshold. about gives the context for a checkpoint.
func (s *Service) MaybeCompact(ctx context.Context, sess *store.Session, about func() Context) (bool, error) {
	c, err := s.load(ctx, sess)
	if err != nil {
		return false, err
	}
	return s.maybeCompact(ctx, c, about)
}

// MaybeCompactLoaded is MaybeCompact using events and surface the caller already loaded.
func (s *Service) MaybeCompactLoaded(ctx context.Context, sess *store.Session, events []store.Event, surface *store.Surface, about func() Context) (bool, error) {
	c, err := s.loadFromEvents(sess, events, surface)
	if err != nil {
		return false, err
	}
	return s.maybeCompact(ctx, c, about)
}

func (s *Service) maybeCompact(ctx context.Context, c *conversation, about func() Context) (bool, error) {
	if c.total < c.limit {
		return false, nil
	}
	paused := s.isPaused(c.sess.ID, pauseKey(c.model))
	plan, saved := planPrunes(c.old(), s.cfg.Settings().PruneMinBytes, c.readable())
	if len(plan) > 0 && (paused || float64(c.total-saved/4) <= float64(c.limit)*pruneTarget) {
		return true, applyPrunes(ctx, s.store, c.sess.ID, plan)
	}
	if paused {
		return false, nil
	}
	done, err := s.fold(ctx, c, false, about)
	if err != nil && ctx.Err() == nil {
		s.pause(c.sess.ID, pauseKey(c.model), errors.Is(err, llm.ErrContextOverflow))
	}
	return done, err
}

// RepairOverflow makes room after the model refused a request as too long. When no usable summary can be had, the
// checkpoint goes without one, since a session that cannot go on is worse.
func (s *Service) RepairOverflow(ctx context.Context, sess *store.Session, about func() Context) (bool, error) {
	c, err := s.load(ctx, sess)
	if err != nil {
		return false, err
	}
	done, err := s.fold(ctx, c, true, about)
	if done || ctx.Err() != nil {
		return done, err
	}
	if c, lerr := s.load(ctx, sess); lerr == nil {
		if plan, _ := planPrunes(c.entries, s.cfg.Settings().PruneMinBytes, c.readable()); len(plan) > 0 {
			return true, applyPrunes(ctx, s.store, sess.ID, plan)
		}
	}
	return false, err
}

// CompactManual compacts now, however long the conversation is. It reports false if there is nothing to gain.
func (s *Service) CompactManual(ctx context.Context, sess *store.Session, about func() Context) (bool, error) {
	c, err := s.load(ctx, sess)
	if err != nil {
		return false, err
	}
	return s.fold(ctx, c, false, about)
}

func (c *conversation) readable() bool {
	if c.sess.RequestHeader == nil {
		return false
	}
	return slices.ContainsFunc(c.sess.RequestHeader.Tools, func(t config.ToolSpec) bool { return t.Name == "session_read" })
}

// old returns the entries before the recent messages, whose tool results may be shortened.
func (c *conversation) old() []store.SurfaceEntry {
	end, left := unreadStep(c.entries), c.recent
	for ; end > 0; end-- {
		if left -= estimateMessageTokens(c.entries[end-1].Message); left < 0 {
			break
		}
	}
	return c.entries[:end]
}

// fold replaces the answered part of the conversation with a checkpoint. A history that does not fit into one summary
// request is folded in parts, from the oldest on, so that every message is read once.
func (s *Service) fold(ctx context.Context, c *conversation, overflow bool, about func() Context) (done bool, err error) {
	for range maxParts {
		end := answeredEnd(c.entries, overflow)
		if end == 0 {
			return done, nil
		}
		fresh := c.entries[:end]
		if done {
			fresh = fresh[1:] // after the checkpoint of the last round
		}
		if estimateEntries(fresh) < minSpan {
			return done, nil
		}
		whole, err := s.foldPart(ctx, c, end, overflow, about())
		if err != nil {
			return done, err
		}
		done = true
		if whole {
			s.resume(c.sess.ID)
			return true, nil
		}
		if c, err = s.load(ctx, c.sess); err != nil {
			return done, err
		}
	}
	return done, nil
}

// foldPart writes one checkpoint for the first end entries, or for fewer when they do not fit. whole reports which.
func (s *Service) foldPart(ctx context.Context, c *conversation, end int, overflow bool, about Context) (whole bool, err error) {
	first := c.entries[0].EndSeq
	if _, err := s.store.AppendEvent(ctx, c.sess.ID, store.EventInput{
		Kind: store.KindCompactionStart, Source: "system",
		Payload: map[string]any{"startSeq": first, "endSeq": c.entries[end-1].EndSeq},
	}); err != nil {
		return false, err
	}
	defer func() {
		_, _ = s.store.AppendEvent(context.Background(), c.sess.ID, store.EventInput{
			Kind: store.KindCompactionEnd, Source: "system", Payload: map[string]any{"startSeq": first},
		})
	}()

	resp, n, err := s.summarize(ctx, c, end)
	if err != nil {
		if !overflow || ctx.Err() != nil || !errors.Is(err, errUnusable) && !errors.Is(err, llm.ErrContextOverflow) {
			return false, err
		}
		resp, n = &llm.ChatResponse{Content: "(No summary could be written. Read the original messages if you need more than what follows.)"}, end
	}
	span, rest := c.entries[:n], c.entries[n:]
	todos := store.LatestTodos(c.events)
	cp := checkpoint{endSeq: span[n-1].EndSeq, readable: c.readable(), context: about.Text, summary: strings.TrimSpace(resp.Content), todos: openTodos(todos)}
	request, at := currentRequest(span, rest)
	cp.request = request
	if n == end {
		cp.addRecent(span, at, c)
	}
	// The gain is measured without the context, which the replaced messages may have held only once.
	if bare := (checkpoint{endSeq: cp.endSeq, summary: cp.summary, recent: cp.recent}).tokens(); bare >= estimateEntries(span) {
		return false, fmt.Errorf("the summary is not shorter than what it replaces; %w", errUnusable)
	}
	_, err = s.store.AppendEvent(ctx, c.sess.ID, store.EventInput{
		Kind:   store.KindCompactionSum,
		Source: "system",
		Payload: store.Checkpoint{
			Content: cp.summary, WireContent: cp.String(),
			SurfaceOp: store.SurfaceOp{Op: "replace", StartSeq: first, EndSeq: cp.endSeq},
			Request:   request, Todos: todos, ContextHash: about.Hash, Instructions: about.Instructions,
		},
		Telemetry:  resp.Telemetry,
		SearchText: cp.summary,
	})
	return n == end, err
}

// addRecent fills in the newest messages of the span, in at most half the room that is left below the threshold.
func (cp *checkpoint) addRecent(span []store.SurfaceEntry, requestAt int, c *conversation) {
	room := float64(c.limit)/c.scale - float64(c.header+estimateEntries(c.entries[len(span):])+cp.tokens())
	budget := min(c.recent, int(room/2), estimateEntries(span)/2)
	recent, from := recentMessages(span, budget)
	cp.recent = recent
	if requestAt >= from && span[requestAt].Kind == store.KindUserMessage && len(cp.request) <= quotedHead {
		cp.request = "" // it is among them
	}
}

// summarize asks for a summary of the first end entries. When they do not fit, it first shortens the tool results in the
// request, then takes fewer entries, and at last shortens every text; n is how many entries it covers.
func (s *Service) summarize(ctx context.Context, c *conversation, end int) (resp *llm.ChatResponse, n int, err error) {
	least := 1
	if c.entries[0].Kind == store.KindCompactionSum {
		least = 2 // folding only the last checkpoint would get nowhere
	}
	room := float64(c.model.ContextWindow) * 0.92 // leaves some for the summary
	cut, all := 0, false
	n = end
	for {
		msgs, tokens := replay(c.entries[:n], cut, all, c.readable())
		err = fmt.Errorf("%w: the history to summarize has about %d tokens", llm.ErrContextOverflow, tokens)
		if float64(c.header+tokens)*c.scale <= room {
			resp, err = s.ask(ctx, c, msgs)
		}
		if !errors.Is(err, llm.ErrContextOverflow) {
			return resp, n, err
		}
		if cut == 0 {
			cut = quotedResultHead + quotedResultTail
			if _, less := replay(c.entries[:n], cut, all, c.readable()); less < tokens*9/10 {
				continue
			}
		}
		shorter := balancedEnd(c.entries, n/2)
		if shorter < least {
			shorter = nextBalanced(c.entries, least, n)
		}
		switch {
		case shorter >= least && shorter < n:
			n = shorter
		case !all:
			all = true // a single step is too long
		default:
			return nil, 0, err
		}
	}
}

// replay returns the messages exactly as the model last saw them, so the whole span is a KV-cache hit. With cut set,
// tool results are shortened to about that many bytes, and with all set, so are messages.
func replay(span []store.SurfaceEntry, cut int, all, readable bool) (msgs []store.WireMessage, tokens int) {
	msgs = make([]store.WireMessage, 0, len(span)+1)
	for _, e := range span {
		m := e.Message
		if cut > 0 && m.Role == "tool" {
			m.Content, m.Images = cutResult(e, cut, readable), nil
		}
		if all && m.Role != "tool" && e.Kind != store.KindCompactionSum {
			m.Content, m.Images = store.CutMiddle(m.Content, quotedHead, quotedTail, "[… shortened …]"), nil
		}
		msgs = append(msgs, m)
		tokens += estimateMessageTokens(m)
	}
	return msgs, tokens
}

func (s *Service) ask(ctx context.Context, c *conversation, msgs []store.WireMessage) (*llm.ChatResponse, error) {
	var systemPrompt string
	var toolsJSON []byte
	if c.sess.RequestHeader != nil {
		systemPrompt = c.sess.RequestHeader.SystemPrompt
		toolsJSON = c.sess.RequestHeader.ToolsJSON
	}
	resp, err := s.llm.StreamChat(ctx, llm.ChatRequest{
		Endpoint:     c.model.Endpoint,
		Model:        c.model.Model,
		Effort:       c.sess.Effort,
		TextOnly:     c.model.TextOnly,
		SystemPrompt: systemPrompt,
		ToolsJSON:    toolsJSON,
		Messages:     append(msgs, store.WireMessage{Role: "user", Content: summaryPrompt}),
	}, nil)
	switch {
	case err != nil:
		return nil, err
	case strings.TrimSpace(resp.Content) == "":
		return nil, fmt.Errorf("the model returned no summary; %w", errUnusable)
	case resp.Truncated:
		return nil, fmt.Errorf("the summary was cut off at the model's output limit; %w", errUnusable)
	}
	return resp, nil
}

// pauseKey tells models apart, also those of the same name at different endpoints.
func pauseKey(m config.ModelConfig) string { return m.Endpoint + "\n" + m.Model }

func (s *Service) isPaused(id uuid.UUID, model string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.paused[id]
	return ok && p.model == model && time.Now().Before(p.until)
}

// pause waits longer after each failure in a row. A history that does not fit will not fit a minute later either.
func (s *Service) pause(id uuid.UUID, model string, tooLong bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.paused[id]
	if len(s.paused) > 64 {
		now := time.Now()
		for k, v := range s.paused {
			if now.Sub(v.until) > longestPause {
				delete(s.paused, k)
			}
		}
	}
	if p.model != model {
		p = pause{model: model}
	}
	wait := min(firstPause<<min(p.fails, 10), longestPause)
	if tooLong {
		wait = longestPause
	}
	p.fails++
	p.until = time.Now().Add(wait)
	s.paused[id] = p
}

func (s *Service) resume(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.paused, id)
}
