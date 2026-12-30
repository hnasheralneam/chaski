package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)

type Bridge struct {
	cfg       *config.Config
	store     *store.Store
	agent     *agent.Manager
	dg        *discordgo.Session
	msg       Messenger
	blobs     *blobs.Store
	channelID string

	mu        sync.Mutex
	editors   map[uuid.UUID]*StreamEditor
	pending   map[string]string              // sessionID -> Discord messageID with ⏳ reaction
	asked     map[uuid.UUID]messageRef       // approval requests waiting for an answer
	questions map[uuid.UUID]*discordQuestion // question prompts waiting for an answer
	names     map[string]string              // thread ID -> the name last given to it
	// noThread holds the sessions found without a thread during the step being streamed.
	noThread map[uuid.UUID]bool

	// lookup reads a session without its header. A streamed session is asked once a step whether it has a thread.
	lookup func(context.Context, uuid.UUID) (*store.SessionMeta, error)

	// asideSlots holds one token per side question being answered, so they cannot pile up without end.
	asideSlots chan struct{}
	regOnce    sync.Once
}

// maxAside limits how many side questions Chaski answers at once.
const maxAside = 2

func New(cfg *config.Config, st *store.Store, mgr *agent.Manager, bl *blobs.Store) (*Bridge, error) {
	return NewWithCredentials(cfg, st, mgr, bl, cfg.Discord.BotToken, cfg.Discord.ChannelID)
}

func NewWithCredentials(cfg *config.Config, st *store.Store, mgr *agent.Manager, bl *blobs.Store, botToken, channelID string) (*Bridge, error) {
	dg, err := discordgo.New("Bot " + botToken)
	if err != nil {
		return nil, err
	}
	dg.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent | discordgo.IntentsGuilds
	b := &Bridge{
		cfg:        cfg,
		store:      st,
		agent:      mgr,
		dg:         dg,
		msg:        &discordMessenger{dg: dg},
		blobs:      bl,
		channelID:  channelID,
		editors:    make(map[uuid.UUID]*StreamEditor),
		pending:    make(map[string]string),
		asked:      make(map[uuid.UUID]messageRef),
		questions:  make(map[uuid.UUID]*discordQuestion),
		names:      make(map[string]string),
		noThread:   make(map[uuid.UUID]bool),
		lookup:     st.GetSessionMeta,
		asideSlots: make(chan struct{}, maxAside),
	}
	dg.AddHandler(b.onReady)
	dg.AddHandler(b.onMessageCreate)
	dg.AddHandler(b.onInteractionCreate)
	return b, nil
}

func (b *Bridge) onReady(_ *discordgo.Session, _ *discordgo.Ready) {
	b.regOnce.Do(func() {
		go b.registerCommands()
	})
}

// BotUsername returns the connected bot's username if available.
func (b *Bridge) BotUsername() string {
	if b == nil || b.dg == nil || b.dg.State == nil || b.dg.State.User == nil {
		return ""
	}
	return b.dg.State.User.Username
}

func (b *Bridge) Start(ctx context.Context) error {
	if err := b.dg.Open(); err != nil {
		return err
	}
	if b.dg.State != nil && b.dg.State.User != nil {
		b.regOnce.Do(func() {
			go b.registerCommands()
		})
	}
	go b.watchEvents(ctx)
	go b.watchStreams(ctx)
	go func() {
		<-ctx.Done()
		_ = b.dg.Close()
	}()
	return nil
}

func (b *Bridge) registerCommands() {
	if b.dg.State == nil || b.dg.State.User == nil {
		return
	}
	cmds := []*discordgo.ApplicationCommand{
		{Name: "interrupt", Description: "Interrupt the active run in this thread", Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "prompt", Description: "New instruction", Required: true},
		}},
		{Name: "btw", Description: "Ask a side question without interrupting or saving it", Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "question", Description: "Your question", Required: true},
		}},
		{Name: "goal", Description: "Work toward a goal on its own until it is reached", Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "goal", Description: "What to achieve, or pause, resume, or clear. Leave empty to see the goal."},
		}},
		{Name: "mode", Description: "View or change this session's mode (ask, plan, or full)", Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "mode",
				Description: "ask (ask first), plan (read-only planning), or full (full access)",
				Choices: []*discordgo.ApplicationCommandOptionChoice{
					{Name: "ask — Ask before risky calls", Value: store.ApprovalAsk},
					{Name: "plan — Read-only planning", Value: store.ApprovalPlan},
					{Name: "full — Full access", Value: store.ApprovalFull},
				},
			},
		}},
		{Name: "continue", Description: "Continue the last run where it stopped"},
		{Name: "stop", Description: "Stop the active run in this thread"},
		{Name: "compact", Description: "Compact session context in this thread"},
	}
	if _, err := b.dg.ApplicationCommandBulkOverwrite(b.dg.State.User.ID, "", cmds); err != nil {
		for _, c := range cmds {
			_, _ = b.dg.ApplicationCommandCreate(b.dg.State.User.ID, "", c)
		}
	}
}

// isAllowedScope enforces guild-only scope bound strictly to DISCORD_CHANNEL_ID and its child threads.
func isAllowedScope(guildID, channelID, parentID, configuredChannelID string) bool {
	if guildID == "" || configuredChannelID == "" {
		return false
	}
	return channelID == configuredChannelID || parentID == configuredChannelID
}

func (b *Bridge) onMessageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m.Author == nil || m.Author.Bot || m.GuildID == "" {
		return
	}
	ch, err := s.State.Channel(m.ChannelID)
	if err != nil {
		ch, err = s.Channel(m.ChannelID)
		if err != nil {
			return
		}
	}
	if !isAllowedScope(m.GuildID, m.ChannelID, ch.ParentID, b.channelID) {
		return
	}

	ctx := context.Background()
	content := strings.TrimSpace(m.Content)
	if content == "" && len(m.Attachments) == 0 {
		return
	}

	// Top-level message in DISCORD_CHANNEL_ID starts a new session + thread.
	if m.ChannelID == b.channelID {
		header, err := b.cfg.Snapshot()
		if err != nil {
			return
		}
		goal, isGoal := strings.CutPrefix(content, "!goal ")
		content = strings.TrimSpace(goal)
		approvalMode := ""
		if !isGoal {
			if planned, isPlan := strings.CutPrefix(content, "!plan "); isPlan {
				content = strings.TrimSpace(planned)
				approvalMode = store.ApprovalPlan
			}
		}
		thread, err := s.MessageThreadStartComplex(m.ChannelID, m.ID, &discordgo.ThreadStart{
			Name:                trimThreadName(content),
			AutoArchiveDuration: 1440,
		})
		if err != nil {
			return
		}
		sess, err := b.store.CreateSession(ctx, store.NewSession{
			Title: trimThreadName(content), ModelAlias: b.cfg.Settings().DefaultAlias, WorkspacePath: b.cfg.Workspace.Path, Header: header,
			Approval: approvalMode, DiscordMsgID: m.ID, DiscordThreadID: thread.ID,
		})
		if err != nil {
			log.Printf("discord: create session: %v", err)
			_, _ = b.msg.Send(thread.ID, "Could not start a session.")
			return
		}
		if isGoal {
			_, _ = b.msg.Send(thread.ID, b.goal(sess.ID, content, b.receive(ctx, m)...))
			return
		}
		b.agent.Queue(sess.ID, content, agent.SourceDiscord, b.receive(ctx, m)...)
		return
	}

	// Child thread message routes to the linked session.
	sess, err := b.store.GetSessionByDiscordThread(ctx, m.ChannelID)
	if err != nil {
		return
	}
	if strings.HasPrefix(content, "!interrupt") {
		prompt := strings.TrimSpace(strings.TrimPrefix(content, "!interrupt"))
		if prompt != "" {
			b.agent.Interrupt(sess.ID, prompt, "discord")
		} else {
			b.agent.Stop(sess.ID)
		}
		return
	}
	if question, ok := strings.CutPrefix(content, "!btw "); ok {
		b.startAside(sess.ID, m.ChannelID, strings.TrimSpace(question))
		return
	}
	if content == "!goal" || strings.HasPrefix(content, "!goal ") {
		_, _ = b.msg.Send(m.ChannelID, b.goal(sess.ID, strings.TrimPrefix(content, "!goal"), b.receive(ctx, m)...))
		return
	}
	if content == "!mode" || strings.HasPrefix(content, "!mode ") {
		_, _ = b.msg.Send(m.ChannelID, b.setMode(ctx, sess, strings.TrimSpace(strings.TrimPrefix(content, "!mode"))))
		return
	}
	if b.answerPendingQuestion(sess.ID, m.ChannelID, content) {
		return
	}
	if b.agent.IsBusy(sess.ID) {
		_ = s.MessageReactionAdd(m.ChannelID, m.ID, "⏳")
		b.mu.Lock()
		b.pending[sess.ID.String()] = m.ChannelID + ":" + m.ID
		b.mu.Unlock()
	}
	b.agent.Steer(sess.ID, content, agent.SourceDiscord, b.receive(ctx, m)...)
}

func (b *Bridge) onInteractionCreate(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type == discordgo.InteractionMessageComponent {
		if strings.HasPrefix(i.MessageComponentData().CustomID, "question:") {
			b.onQuestionButton(s, i)
		} else {
			b.onApprovalButton(s, i)
		}
		return
	}
	if i.Type == discordgo.InteractionModalSubmit {
		b.onQuestionModal(s, i)
		return
	}
	if i.GuildID == "" || i.Type != discordgo.InteractionApplicationCommand {
		return
	}
	ch, err := s.State.Channel(i.ChannelID)
	if err != nil {
		ch, err = s.Channel(i.ChannelID)
		if err != nil {
			return
		}
	}
	if !isAllowedScope(i.GuildID, i.ChannelID, ch.ParentID, b.channelID) {
		return
	}
	sess, err := b.store.GetSessionByDiscordThread(context.Background(), i.ChannelID)
	if err != nil {
		return
	}
	name := i.ApplicationCommandData().Name
	reply := "Done."
	switch name {
	case "stop":
		b.agent.Stop(sess.ID)
		reply = "Stopped active run."
	case "continue":
		reply = "Continuing."
		if err := b.agent.Resume(context.Background(), sess.ID, agent.SourceDiscord); err != nil {
			reply = "Could not continue: " + err.Error()
		}
	case "compact":
		go func() {
			if err := b.agent.Compact(context.Background(), sess.ID); err != nil {
				_, _ = b.msg.Send(i.ChannelID, "Could not compact: "+err.Error())
			}
		}()
		reply = "Compacting session..."
	case "btw":
		if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
			question := opts[0].StringValue()
			b.startAside(sess.ID, i.ChannelID, question)
			reply = "> " + store.Truncate(question, rolloverLimit)
		}
	case "goal":
		command := ""
		if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
			command = opts[0].StringValue()
		}
		reply = b.goal(sess.ID, command)
	case "mode":
		mode := ""
		if opts := i.ApplicationCommandData().Options; len(opts) > 0 {
			mode = opts[0].StringValue()
		}
		reply = b.setMode(context.Background(), sess, mode)
	case "interrupt":
		opts := i.ApplicationCommandData().Options
		if len(opts) > 0 {
			b.agent.Interrupt(sess.ID, opts[0].StringValue(), "discord")
			reply = "Interrupted active run."
		}
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: reply},
	})
}

// setMode views or updates a session's approval/execution mode from Discord.
func (b *Bridge) setMode(ctx context.Context, sess *store.Session, raw string) string {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return fmt.Sprintf("Current mode: **%s**.", sess.Approval)
	}
	switch mode {
	case store.ApprovalAsk, store.ApprovalPlan, store.ApprovalFull:
	default:
		return "Mode must be `ask`, `plan`, or `full`."
	}
	if err := b.store.UpdateSessionOptions(ctx, sess.ID, "", mode, nil); err != nil {
		return "Could not change mode: " + err.Error()
	}
	switch mode {
	case store.ApprovalPlan:
		return "Mode set to **plan** (read-only planning)."
	case store.ApprovalFull:
		return "Mode set to **full** (full access)."
	default:
		return "Mode set to **ask** (ask first)."
	}
}

// goal runs a goal command and says where the goal stands now.
func (b *Bridge) goal(sessionID uuid.UUID, command string, attachments ...store.Attachment) string {
	ctx := context.Background()
	var goal *store.Goal
	var err error
	if strings.TrimSpace(command) == "" {
		var sess *store.Session
		if sess, err = b.store.GetSession(ctx, sessionID); err == nil {
			goal = sess.Goal
		}
	} else {
		goal, err = b.agent.Goal(ctx, sessionID, command, attachments...)
	}
	if err != nil {
		return "Could not do that: " + err.Error()
	}
	if goal == nil {
		return "No goal is set."
	}
	reply := fmt.Sprintf("Goal %s, round %d of %d: %s", goal.Status, goal.Rounds, goal.MaxRounds, store.Truncate(goal.Objective, 1000))
	if goal.Note != "" {
		reply += "\n> " + store.Truncate(goal.Note, 500)
	}
	return reply
}

// startAside answers a side question in the background, at most maxAside at once. More than that are turned away
// rather than starting another model call.
func (b *Bridge) startAside(sessionID uuid.UUID, channelID, question string) {
	select {
	case b.asideSlots <- struct{}{}:
	default:
		_, _ = b.msg.Send(channelID, "Chaski is already answering other side questions; try again in a minute.")
		return
	}
	go func() {
		defer func() { <-b.asideSlots }()
		b.aside(sessionID, channelID, question)
	}()
}

// aside posts the answer to a side question, in as many messages as it needs.
func (b *Bridge) aside(sessionID uuid.UUID, channelID, question string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	answer, err := b.agent.Aside(ctx, sessionID, question, nil)
	if err != nil {
		answer = "Could not answer: " + err.Error()
	}
	for answer != "" {
		part := store.Truncate(answer, rolloverLimit)
		_, _ = b.msg.Send(channelID, part)
		answer = answer[len(part):]
	}
}

func (b *Bridge) watchEvents(ctx context.Context) {
	b.store.Listen(ctx, func(n store.Notification) {
		id, err := uuid.Parse(n.SessionID)
		if err != nil {
			return
		}
		sess, err := b.store.GetSessionMeta(ctx, id)
		if err != nil {
			return
		}

		// Only sessions linked to Discord (started from Discord) mirror events to Discord.
		if sess.DiscordThreadID == nil {
			return
		}
		if n.Type == "session_updated" {
			b.rename(*sess.DiscordThreadID, trimThreadName(sess.Title))
			return
		}
		if n.Type == "event" && n.Kind == store.KindSystemNotice {
			events, err := b.store.ReadEventsRange(ctx, id, n.Seq, n.Seq)
			if err == nil && len(events) == 1 {
				var p struct {
					Message string `json:"message"`
					Problem string `json:"problem"`
				}
				if json.Unmarshal(events[0].Payload, &p) == nil && p.Message != "" {
					if p.Problem != "" {
						p.Message += " Use /continue to pick up where it stopped."
					}
					_, _ = b.msg.Send(*sess.DiscordThreadID, "> "+store.Truncate(p.Message, rolloverLimit))
				}
			}
			return
		}
		if n.Type == "event" && n.Kind == store.KindUserMessage {
			events, err := b.store.ReadEventsRange(ctx, id, n.Seq, n.Seq)
			if err == nil && len(events) == 1 && events[0].Source == agent.SourceDiscord {
				b.clearPendingReaction(n.SessionID)
			}
			if err == nil && len(events) == 1 && (events[0].Source == agent.SourceWeb || events[0].Source == agent.SourceExternal) {
				var p struct {
					Content string `json:"content"`
				}
				if json.Unmarshal(events[0].Payload, &p) == nil && p.Content != "" {
					prefix := "**Web:** "
					if events[0].Source == agent.SourceExternal {
						prefix = "**External:** "
					}
					_, _ = b.msg.Send(*sess.DiscordThreadID, prefix+store.Truncate(p.Content, rolloverLimit))
				}
			}
		}
	})
}

// rename gives a thread its session's title. Discord allows two renames in ten minutes and the client waits its turn,
// so this happens in the background, and only when the title changed.
func (b *Bridge) rename(threadID, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.names[threadID] == name {
		return
	}
	if ch, err := b.dg.State.Channel(threadID); err == nil && b.names[threadID] == "" && ch.Name == name {
		return
	}
	if len(b.names) > 1000 {
		clear(b.names)
	}
	b.names[threadID] = name
	go func() { _, _ = b.dg.ChannelEditComplex(threadID, &discordgo.ChannelEdit{Name: name}) }()
}

// streamStep is text to add to a session's message, or the end of that message.
type streamStep struct {
	session uuid.UUID
	delta   strings.Builder
	end     bool
}

// streamQueue holds what is still to be shown while Discord limits how fast messages may change. Text that waits is
// joined, so the queue drops nothing and stays short.
type streamQueue struct {
	mu    sync.Mutex
	steps []*streamStep
	ready chan struct{} // holds a value while there may be steps to take
}

func newStreamQueue() *streamQueue { return &streamQueue{ready: make(chan struct{}, 1)} }

func (q *streamQueue) add(session uuid.UUID, delta string, end bool) {
	q.mu.Lock()
	var step *streamStep
	// Steps of other sessions may lie in between: each session has a message of its own.
	for i := len(q.steps) - 1; i >= 0 && step == nil; i-- {
		if q.steps[i].session == session {
			step = q.steps[i]
		}
	}
	if step == nil || step.end && !end {
		step = &streamStep{session: session}
		q.steps = append(q.steps, step)
	}
	step.delta.WriteString(delta)
	step.end = step.end || end
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *streamQueue) take() []*streamStep {
	q.mu.Lock()
	defer q.mu.Unlock()
	steps := q.steps
	q.steps = nil
	return steps
}

func (b *Bridge) watchStreams(ctx context.Context) {
	queue := newStreamQueue()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		for {
			select {
			case <-ctx.Done():
				return
			case <-queue.ready:
			}
			for _, step := range queue.take() {
				if ctx.Err() != nil {
					return
				}
				if step.delta.Len() > 0 {
					b.stream(ctx, step.session, step.delta.String())
				}
				if step.end {
					b.finish(step.session)
				}
			}
		}
	}()
	defer func() { <-workerDone }()

	for ctx.Err() == nil {
		b.followAgent(ctx, queue)
	}
}

// followAgent follows the agent's events until ctx ends or the agent drops this subscriber for falling behind.
func (b *Bridge) followAgent(ctx context.Context, queue *streamQueue) {
	ch, unsub := b.agent.Subscribe()
	defer unsub()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				log.Printf("discord: fell behind the agent's events; subscribing again")
				return
			}
			id, err := uuid.Parse(ev.SessionID)
			if err != nil {
				continue
			}
			switch ev.Type {
			case "approval":
				if req, ok := ev.Data.(*agent.Approval); ok {
					status := ev.Status
					go b.showApproval(ctx, req, status)
				}
			case "assistant_delta":
				queue.add(id, ev.Delta, false)
			case "assistant_end":
				queue.add(id, "", true) // each step's text is a message of its own
			case "session_status":
				if ev.Status == "running" {
					sid := ev.SessionID
					go b.clearPendingReaction(sid)
				}
				if ev.Status == "idle" {
					queue.add(id, "", true)
				}
			}
		}
	}
}

// stream adds text to the message that shows a session's current step.
func (b *Bridge) stream(ctx context.Context, id uuid.UUID, delta string) {
	// A session without a thread is left alone for the rest of the step, and the database is not asked under the lock.
	b.mu.Lock()
	ed, alone := b.editors[id], b.noThread[id]
	b.mu.Unlock()
	if ed == nil && !alone {
		thread, err := b.threadOf(ctx, id)
		b.mu.Lock()
		if err == nil {
			if thread == nil {
				b.noThread[id] = true
			} else {
				ed = NewStreamEditor(b.msg, *thread)
				b.editors[id] = ed
			}
		}
		b.mu.Unlock()
	}
	if ed != nil {
		ed.Append(delta)
	}
}

// threadOf returns the thread a session's replies go to, or nil when it has none.
func (b *Bridge) threadOf(ctx context.Context, id uuid.UUID) (*string, error) {
	sess, err := b.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	return sess.DiscordThreadID, nil
}

func (b *Bridge) finish(id uuid.UUID) {
	b.mu.Lock()
	ed := b.editors[id]
	delete(b.editors, id)
	delete(b.noThread, id) // the next step asks again
	b.mu.Unlock()
	if ed != nil {
		ed.Finish()
	}
}

func (b *Bridge) clearPendingReaction(sessionID string) {
	b.mu.Lock()
	ref, ok := b.pending[sessionID]
	delete(b.pending, sessionID)
	b.mu.Unlock()
	if !ok {
		return
	}
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) == 2 {
		_ = b.dg.MessageReactionRemove(parts[0], parts[1], "⏳", "@me")
	}
}

// Notify posts text to the session's Discord thread when it has one, or else to the bridge's configured channel.
func (b *Bridge) Notify(ctx context.Context, sessionID *uuid.UUID, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	target := b.channelID
	if sessionID != nil && b.lookup != nil {
		if sess, err := b.lookup(ctx, *sessionID); err == nil && sess != nil && sess.DiscordThreadID != nil && *sess.DiscordThreadID != "" {
			target = *sess.DiscordThreadID
		}
	}
	if target == "" {
		return nil
	}
	_, err := b.msg.Send(target, store.Truncate(text, rolloverLimit))
	return err
}

func trimThreadName(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if s == "" {
		return "New Session"
	}
	return store.Truncate(s, 90)
}
