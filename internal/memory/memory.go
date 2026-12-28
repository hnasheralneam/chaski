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

	"github.com/google/uuid"
)

const (
	quietFor = 30 * time.Minute
	interval = 5 * time.Minute
	page     = "user"
	maxFacts = 3
	maxFact  = 240
	// Messages are read in parts of this size, so that a long session is read to its end.
	maxMessages = 12_000

	firstPause, longestPause = 10 * time.Minute, 24 * time.Hour
)

// Saving is meant to be rare: past sessions stay searchable, and a page full of trivia hides what matters.
const instructions = `Below are messages a user sent to their assistant, oldest first, and a numbered list of what is already remembered about them.
List only NEW lasting facts the user stated about themselves that would help in unrelated future conversations: who they are, standing preferences, rules the assistant must always follow.
Leave out the current task, project details, one-time requests, guesses, secrets and passwords, and anything already remembered in other words. Old conversations stay searchable, so when in doubt, leave it out. Most conversations contain nothing to save.
If a message shows that something remembered is no longer true, give the new fact with the numbers it replaces, so that the list never contradicts itself. If only the old fact ended, leave the text empty. If the user changed their mind several times, only the last message counts.
Reply with JSON only: {"facts": []} or {"facts": [{"text": "short present-tense sentence", "replaces": []}]}. "replaces" holds numbers from the list, such as [2].`

// fact is one change to what is remembered: a new line, one that takes the place of others, or, without text, their end.
type fact struct {
	Text     string
	Replaces []int
}

func (f *fact) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &f.Text) == nil {
		return nil
	}
	var p struct {
		Text     string `json:"text"`
		Replaces []int  `json:"replaces"`
	}
	err := json.Unmarshal(raw, &p)
	f.Text, f.Replaces = p.Text, p.Replaces
	return err
}

type Service struct {
	cfg   *config.Config
	store *store.Store
	llm   *llm.Client
	wiki  *wiki.Manager

	paused map[uuid.UUID]pause // only the review loop uses it
}

// pause keeps a session whose review fails from being tried every time, and from holding up the others.
type pause struct {
	fails int
	until time.Time
}

func New(cfg *config.Config, st *store.Store, client *llm.Client, w *wiki.Manager) *Service {
	return &Service{cfg: cfg, store: st, llm: client, wiki: w, paused: make(map[uuid.UUID]pause)}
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
	// A page that peers can read must not grow by itself. The sessions are read once it is private again.
	if shared, err := s.store.HasPeerGrantsForSlug(ctx, page); err != nil || shared {
		return err
	}
	var skip []uuid.UUID
	now := time.Now()
	for id, p := range s.paused {
		if now.Before(p.until) {
			skip = append(skip, id)
		} else if now.Sub(p.until) > longestPause {
			delete(s.paused, id)
		}
	}
	sessions, err := s.store.SessionsToReview(ctx, quietSince, skip)
	if err != nil {
		return err
	}
	var failed []error
	for _, sess := range sessions {
		err := s.review(ctx, sess)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			delete(s.paused, sess.ID)
			continue
		}
		failed = append(failed, fmt.Errorf("session %s: %w", sess.ID, err))
		p := s.paused[sess.ID]
		p.until = time.Now().Add(min(firstPause<<min(p.fails, 10), longestPause))
		p.fails++
		s.paused[sess.ID] = p
	}
	return errors.Join(failed...)
}

func (s *Service) review(ctx context.Context, sess store.Session) error {
	events, err := s.store.ReadEventsRange(ctx, sess.ID, sess.MemorySeq+1, sess.LastSeq)
	if err != nil {
		return err
	}
	var said strings.Builder
	var read int64
	learn := func() error {
		if said.Len() == 0 {
			return nil
		}
		if err := s.learn(ctx, said.String()); err != nil {
			return err
		}
		said.Reset()
		return s.store.MarkReviewed(ctx, sess.ID, read)
	}
	for _, ev := range store.ActiveEvents(events) {
		if ev.Kind != store.KindUserMessage || (ev.Source != "web" && ev.Source != "discord") {
			continue
		}
		var p struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		line := fmt.Sprintf("- %s\n", store.CutMiddle(p.Content, 1000, 500, "[…]"))
		if said.Len()+len(line) > maxMessages {
			if err := learn(); err != nil {
				return err
			}
		}
		said.WriteString(line)
		read = ev.Seq
	}
	if err := learn(); err != nil {
		return err
	}
	return s.store.MarkReviewed(ctx, sess.ID, sess.LastSeq)
}

// learn has the model look for lasting facts in some messages, and saves them.
func (s *Service) learn(ctx context.Context, said string) error {
	text, err := s.wiki.Read(page)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // a page that cannot be read must not be overwritten
	}
	known := bullets(text)
	facts, err := s.ask(ctx, said, text, known)
	if err != nil || len(facts) == 0 {
		return err
	}
	return s.save(facts, known)
}

// bullets returns the lines of a page that hold one fact each.
func bullets(text string) (out []string) {
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, " \t\r\n"); strings.HasPrefix(line, "- ") {
			out = append(out, line)
		}
	}
	return out
}

func (s *Service) ask(ctx context.Context, said, text string, known []string) ([]fact, error) {
	_, model, err := s.cfg.ResolveModel("fast")
	if err != nil {
		if _, model, err = s.cfg.ResolveModel(""); err != nil {
			return nil, err
		}
	}
	var list strings.Builder
	n := 0
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if strings.HasPrefix(line, "- ") {
			n++
			line = fmt.Sprintf("%d. %s", n, line[2:])
		}
		list.WriteString(line + "\n")
	}
	resp, err := s.llm.StreamChat(ctx, llm.ChatRequest{Endpoint: model.Endpoint, Model: model.Model, Messages: []store.WireMessage{{Role: "user", Content: fmt.Sprintf(
		"%s\n\nAlready remembered:\n%s\n\nMessages:\n%s", instructions, cmp.Or(strings.TrimSpace(list.String()), "(nothing)"), said)}}}, nil)
	if err != nil {
		return nil, err
	}
	return parseFacts(resp.Content, len(known)), nil
}

// parseFacts reads the model's reply. Anything it cannot read counts as nothing to save.
func parseFacts(reply string, known int) []fact {
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return nil
	}
	var out struct {
		Facts []fact `json:"facts"`
	}
	if json.Unmarshal([]byte(reply[start:end+1]), &out) != nil {
		return nil
	}
	facts := out.Facts[:0]
	for _, f := range out.Facts {
		f.Text = strings.Join(strings.Fields(f.Text), " ")
		f.Replaces = slices.DeleteFunc(f.Replaces, func(n int) bool { return n < 1 || n > known })
		if (f.Text != "" || len(f.Replaces) > 0) && len(f.Text) <= maxFact && len(facts) < maxFacts {
			facts = append(facts, f)
		}
	}
	return facts
}

// save changes the page as it is now, since it may have been edited while the model was reading. known is the list the
// facts refer to by number.
func (s *Service) save(facts []fact, known []string) error {
	err := s.wiki.Update(page, func(current string, _ bool) (string, error) {
		text := strings.TrimSpace(current)
		lines := strings.Split(text, "\n")
		if text == "" {
			lines = []string{"# User", ""}
		}
		changed := false
		for _, f := range facts {
			var old []int // where the replaced lines are now
			for _, n := range f.Replaces {
				if i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " \t\r") == known[n-1] }); i >= 0 && !slices.Contains(old, i) {
					old = append(old, i)
				}
			}
			slices.Sort(old)
			if s.cfg.Redact(f.Text) != f.Text || len(f.Replaces) > 0 && len(old) == 0 {
				continue // a secret, or a line the user has meanwhile changed
			}
			at := slices.IndexFunc(lines, func(l string) bool { return sameFact(l, f.Text) })
			switch {
			case f.Text == "" || at >= 0:
				old = slices.DeleteFunc(old, func(i int) bool { return i == at })
			case len(old) > 0:
				lines[old[0]], changed = "- "+f.Text, true
				old = old[1:]
			default:
				if len(lines) > 0 && !strings.HasPrefix(lines[len(lines)-1], "- ") && lines[len(lines)-1] != "" {
					lines = append(lines, "")
				}
				lines, changed = append(lines, "- "+f.Text), true
			}
			for _, i := range slices.Backward(old) {
				lines, changed = slices.Delete(lines, i, i+1), true
			}
		}
		if !changed {
			return "", errUnchanged
		}
		return strings.Join(lines, "\n") + "\n", nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	return err
}

var errUnchanged = errors.New("nothing to change")

// sameFact reports whether a line of the page already says exactly this.
func sameFact(line, text string) bool {
	plain := func(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), ".")) }
	return text != "" && strings.HasPrefix(line, "- ") && plain(line[2:]) == plain(text)
}
