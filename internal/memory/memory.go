// Package memory checks quiet sessions for lasting facts about the user and adds them to the wiki.
package memory

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/wiki"
)

const (
	quietFor    = 30 * time.Minute
	interval    = 5 * time.Minute
	page        = "user"
	maxFacts    = 3
	maxFact     = 240
	maxMessages = 12_000
)

// Saving is meant to be rare: past sessions stay searchable, and a page full of trivia hides what matters.
const instructions = `Below are messages a user sent to their assistant, and what is already remembered about them.
List only NEW lasting facts the user stated about themselves that would help in unrelated future conversations: who they are, standing preferences, rules the assistant must always follow.
Leave out the current task, project details, one-time requests, guesses, secrets and passwords, and anything already remembered in other words. Old conversations stay searchable, so when in doubt, leave it out. Most conversations contain nothing to save.
Reply with JSON only: {"facts": []} or {"facts": ["short present-tense sentence"]}.`

type Service struct {
	cfg   *config.Config
	store *store.Store
	llm   *llm.Client
	wiki  *wiki.Manager
}

func New(cfg *config.Config, st *store.Store, client *llm.Client, w *wiki.Manager) *Service {
	return &Service{cfg: cfg, store: st, llm: client, wiki: w}
}

// Start reviews sessions that have gone quiet until ctx ends.
func (s *Service) Start(ctx context.Context) {
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if !s.cfg.Settings().AutoMemory {
				continue
			}
			if err := s.reviewQuiet(ctx, time.Now().Add(-quietFor)); err != nil && ctx.Err() == nil {
				log.Printf("memory: %v", err)
			}
		}
	}()
}

func (s *Service) reviewQuiet(ctx context.Context, quietSince time.Time) error {
	sessions, err := s.store.SessionsToReview(ctx, quietSince)
	if err != nil {
		return err
	}
	var failed []error
	for _, sess := range sessions {
		if err := s.review(ctx, sess); err != nil {
			failed = append(failed, fmt.Errorf("session %s: %w", sess.ID, err))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) review(ctx context.Context, sess store.Session) error {
	events, err := s.store.ReadEventsRange(ctx, sess.ID, sess.MemorySeq+1, sess.LastSeq)
	if err != nil {
		return err
	}
	var said strings.Builder
	for _, ev := range store.ActiveEvents(events) {
		if ev.Kind != store.KindUserMessage || (ev.Source != "web" && ev.Source != "discord") {
			continue
		}
		var p struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		fmt.Fprintf(&said, "- %s\n", store.Truncate(p.Content, 1500))
	}
	if strings.TrimSpace(said.String()) != "" {
		known, err := s.known()
		if err != nil {
			return err
		}
		facts, err := s.ask(ctx, said.String(), known)
		if err != nil {
			return err
		}
		if err := s.save(ctx, facts); err != nil {
			return err
		}
	}
	return s.store.MarkReviewed(ctx, sess.ID, sess.LastSeq)
}

func (s *Service) ask(ctx context.Context, said, known string) ([]string, error) {
	_, model, err := s.cfg.ResolveModel("fast")
	if err != nil {
		if _, model, err = s.cfg.ResolveModel(""); err != nil {
			return nil, err
		}
	}
	resp, err := s.llm.StreamChat(ctx, llm.ChatRequest{Model: model.Model, Messages: []store.WireMessage{{Role: "user", Content: fmt.Sprintf(
		"%s\n\nAlready remembered:\n%s\n\nMessages:\n%s", instructions, cmp.Or(strings.TrimSpace(known), "(nothing)"), store.Truncate(said, maxMessages))}}}, nil)
	if err != nil {
		return nil, err
	}
	return parseFacts(resp.Content), nil
}

// parseFacts reads the model's reply. Anything it cannot read counts as nothing to save.
func parseFacts(reply string) []string {
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return nil
	}
	var out struct {
		Facts []string `json:"facts"`
	}
	if json.Unmarshal([]byte(reply[start:end+1]), &out) != nil {
		return nil
	}
	facts := out.Facts[:0]
	for _, f := range out.Facts {
		if f = strings.Join(strings.Fields(f), " "); f != "" && len(f) <= maxFact && len(facts) < maxFacts {
			facts = append(facts, f)
		}
	}
	return facts
}

// known returns what is already remembered; a page that cannot be read is an error, so it is never overwritten.
func (s *Service) known() (string, error) {
	text, err := s.wiki.Read(page)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return text, err
}

// save adds facts to the page as it is now, since it may have been edited while the model was reading.
// It refuses to auto-append to any wiki page that has active external peer grants.
func (s *Service) save(ctx context.Context, facts []string) error {
	if s.store != nil {
		if shared, err := s.store.HasPeerGrantsForSlug(ctx, page); err == nil && shared {
			return nil
		}
	}
	known, err := s.known()
	if err != nil {
		return err
	}
	facts = slices.DeleteFunc(facts, func(f string) bool {
		return s.cfg.Redact(f) != f || strings.Contains(strings.ToLower(known), strings.ToLower(strings.TrimRight(f, ".")))
	})
	if len(facts) == 0 {
		return nil
	}
	text := strings.TrimSpace(known)
	if text == "" {
		text = "# User"
	}
	if !strings.HasPrefix(text[strings.LastIndex(text, "\n")+1:], "- ") {
		text += "\n"
	}
	return s.wiki.Write(page, text+"\n- "+strings.Join(facts, "\n- ")+"\n")
}
