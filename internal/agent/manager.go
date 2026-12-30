package agent

import (
	"chaski/internal/device"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type StreamEvent struct {
	Type       string          `json:"type"`
	SessionID  string          `json:"session_id"`
	Seq        int64           `json:"seq,omitempty"`
	Delta      string          `json:"delta,omitempty"`
	ToolName   string          `json:"tool_name,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Status     string          `json:"status,omitempty"`
	Outcome    string          `json:"outcome,omitempty"`
	Queue      []QueuedMessage `json:"queue,omitempty"`
	Data       any             `json:"data,omitempty"`
}

// Notice is something worth telling a user who is not looking.
type Notice struct {
	SessionID uuid.UUID
	Title     string
	Body      string
	// Urgent marks work that is blocked on the user.
	Urgent bool
	Took   time.Duration
}

type Compactor interface {
	MaybeCompact(ctx context.Context, sess *store.Session, about func() compaction.Context) (bool, error)
	RepairOverflow(ctx context.Context, sess *store.Session, about func() compaction.Context) (bool, error)
	CompactManual(ctx context.Context, sess *store.Session, about func() compaction.Context) (bool, error)
}

type Manager struct {
	cfg        *config.Config
	store      *store.Store
	llm        *llm.Client
	tools      *tools.Registry
	wiki       *wiki.Manager
	compactor  Compactor
	helpers    helperSlots
	subHelpers helperSlots

	// Notify delivers notices outside the app, such as browser push. It must not block.
	Notify func(Notice)

	approvalMu sync.Mutex
	approvals  map[uuid.UUID]*Approval
	grants     map[string]bool // reasons a user allowed for the rest of a session

	mu        sync.Mutex
	actors    map[uuid.UUID]*SessionActor
	deleting  map[uuid.UUID]struct{} // tombstones so late wakes cannot resurrect deleted sessions
	closed    bool                   // set by Shutdown: new actors accept no work
	done      chan struct{}          // closed by Shutdown: the reaper loop ends
	idleFor   time.Duration          // how long an actor may stay without work before it ends
	reapEvery time.Duration

	subMu sync.RWMutex
	subs  map[chan StreamEvent]struct{}
}

func (m *Manager) Computers() *device.Hub { return &m.tools.Computers }

func NewManager(cfg *config.Config, st *store.Store, client *llm.Client, reg *tools.Registry, w *wiki.Manager) *Manager {
	m := &Manager{
		cfg:      cfg,
		store:    st,
		llm:      client,
		tools:    reg,
		wiki:     w,
		actors:   make(map[uuid.UUID]*SessionActor),
		deleting: make(map[uuid.UUID]struct{}),
		subs:     make(map[chan StreamEvent]struct{}),
		done:     make(chan struct{}),
		idleFor:  defaultActorIdle, reapEvery: defaultReapEvery,

		approvals: make(map[uuid.UUID]*Approval),
		grants:    make(map[string]bool),
	}
	reg.Register("subagent", tools.Typed(m.RunSubagent))
	reg.Register("coding_agent", tools.Typed(m.RunCodingAgent))
	reg.Register(goalTool, tools.Typed(m.runGoalTool))
	reg.Register(questionTool, tools.Typed(m.runQuestionTool))
	reg.Register(credentialTool, tools.Typed(m.runCredentialTool))
	reg.Register(toolHelpTool, tools.Typed(m.runToolHelp))
	reg.Register(tools.UseToolName, tools.Typed(m.runUseTool))
	reg.Jobs.OnChange = m.jobChanged
	cfg.OnSettings = func() { m.Broadcast(StreamEvent{Type: "settings_updated"}) }
	go m.reapLoop()
	return m
}

func (m *Manager) notify(n Notice) {
	if m.Notify != nil {
		m.Notify(n)
	}
}

// jobChanged refreshes clients and, when a job ended, wakes its session with the result.
func (m *Manager) jobChanged(sessionID uuid.UUID, ended *tools.Job) {
	m.Broadcast(StreamEvent{Type: "jobs_updated", SessionID: sessionID.String()})
	if ended == nil || m.tools.Jobs.Reported(ended.ID) {
		return
	}
	msg := newMessage(m.cfg.Redact(jobReport(ended.ID, ended.Command, ended.Status(), ended.Report())), SourceJob, nil)
	msg.jobID = ended.ID
	m.wake(sessionID, msg)
}

func (m *Manager) isDeleting(id uuid.UUID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.deleting[id]
	return ok
}

// wake continues a session with a message no person sent. A session whose actor was ended gets a new one; one that is
// gone is left alone, so a report that arrives late does not bring it back.
func (m *Manager) wake(sessionID uuid.UUID, msg QueuedMessage) {
	if m.isDeleting(sessionID) {
		msg.finish(TurnResult{Status: TurnStopped})
		return
	}
	if _, err := m.store.GetSessionMeta(context.Background(), sessionID); err != nil {
		msg.finish(TurnResult{Status: TurnStopped})
		return
	}
	if _, ok := m.dispatch(sessionID, func(a *SessionActor) bool { return a.enqueue(msg) }); !ok {
		msg.finish(TurnResult{Status: TurnStopped})
	}
}

func (m *Manager) SetCompactor(c Compactor) {
	m.compactor = c
}

func (m *Manager) Subscribe() (<-chan StreamEvent, func()) {
	ch := make(chan StreamEvent, 4096)
	m.subMu.Lock()
	m.subs[ch] = struct{}{}
	m.subMu.Unlock()
	return ch, func() {
		m.subMu.Lock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
		m.subMu.Unlock()
	}
}

func (m *Manager) Broadcast(ev StreamEvent) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for ch := range m.subs {
		select {
		case ch <- ev:
		default:
			log.Printf("agent broadcast: subscriber buffer full; disconnecting slow subscriber")
			delete(m.subs, ch)
			close(ch)
		}
	}
}

func (m *Manager) Actor(sessionID uuid.UUID) *SessionActor {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.actors[sessionID]; ok {
		return a
	}
	a := newSessionActor(m, sessionID)
	if m.closed {
		a.closed = true
		return a
	}
	if _, gone := m.deleting[sessionID]; gone {
		a.closed = true
		return a
	}
	m.actors[sessionID] = a
	go a.run()
	return a
}

// ListQueue peeks at a session's pending messages without starting an actor for it.
func (m *Manager) ListQueue(sessionID uuid.UUID) []QueuedMessage {
	m.mu.Lock()
	a, ok := m.actors[sessionID]
	m.mu.Unlock()
	if !ok {
		return []QueuedMessage{}
	}
	return a.ListQueue()
}

// Recover settles sessions a previous process left mid-turn. Call it once, before serving.
func (m *Manager) Recover(ctx context.Context) error {
	ids, err := m.store.ActiveSessionIDs(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for _, id := range ids {
		sess, err := m.store.GetSession(ctx, id)
		if err != nil {
			log.Printf("recover session %s: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		// Compacting is not a turn, so there is nothing to continue.
		if sess.Status != "compacting" {
			if _, err := m.store.AppendEvent(ctx, id, store.EventInput{
				Kind:    store.KindRunInterrupted,
				Source:  "system",
				Payload: map[string]any{"partial_content": "", "reason": "restart"},
			}); err != nil {
				log.Printf("recover session %s: append interrupted: %v", id, err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		if err := m.store.UpdateSessionStatus(ctx, id, "idle"); err != nil {
			log.Printf("recover session %s: reset status: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
		}
		if sess.Status != "compacting" && sess.ParentID != nil {
			m.notifyParentInterrupted(ctx, sess)
		}
	}
	if err := m.store.PauseActiveGoals(ctx, "The server restarted."); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func (m *Manager) notifyParentInterrupted(ctx context.Context, child *store.Session) {
	parentID := *child.ParentID
	title := child.Title
	if title == "" {
		title = child.ID.String()
	}
	if _, err := m.store.AppendEvent(ctx, parentID, store.EventInput{
		Kind:   store.KindSubagentEvent,
		Source: "system",
		Payload: map[string]any{
			"tool_call_id": child.ParentCallID,
			"status":       "interrupted",
			"reason":       "restart",
			"session_id":   child.ID,
			"title":        title,
		},
	}); err != nil {
		log.Printf("recover subagent %s: notify parent %s (event): %v", child.ID, parentID, err)
	}
	msg := "Subagent \"" + title + "\" was interrupted by a server restart."
	if _, err := m.store.AppendEvent(ctx, parentID, store.EventInput{
		Kind:       store.KindSystemNotice,
		Source:     "system",
		Payload:    map[string]any{"message": msg, "reason": "subagent_restart", "session_id": child.ID},
		SearchText: msg,
	}); err != nil {
		log.Printf("recover subagent %s: notify parent %s (notice): %v", child.ID, parentID, err)
	}
}

// Shutdown interrupts every active turn and waits for each to record where it stopped.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if !m.closed {
		close(m.done)
	}
	m.closed = true
	actors := m.actors
	m.actors = make(map[uuid.UUID]*SessionActor)
	m.mu.Unlock()
	m.helpers.close()
	var wg sync.WaitGroup
	for _, a := range actors {
		wg.Go(func() {
			for _, q := range a.Shutdown() {
				a.appendUnsent(q)
			}
		})
	}
	wg.Wait()
	m.tools.Close()
}

func (m *Manager) Queue(sessionID uuid.UUID, text, source string, attachments ...store.Attachment) QueuedMessage {
	return m.queue(sessionID, newMessage(text, source, attachments))
}

// Steer hands a message to the running turn after its next tool call. Without one, it starts the next turn.
func (m *Manager) Steer(sessionID uuid.UUID, text, source string, attachments ...store.Attachment) QueuedMessage {
	msg := newMessage(text, source, attachments)
	msg.Steer = true
	return m.queue(sessionID, msg)
}

func (m *Manager) queue(sessionID uuid.UUID, msg QueuedMessage) QueuedMessage {
	if _, ok := m.dispatch(sessionID, func(a *SessionActor) bool { return a.enqueue(msg) }); !ok {
		msg.finish(TurnResult{Status: TurnStopped})
		m.keepUnsent(sessionID, msg)
	}
	return msg
}

func (m *Manager) Interrupt(sessionID uuid.UUID, text, source string, attachments ...store.Attachment) {
	msg := newMessage(text, source, attachments)
	if _, ok := m.dispatch(sessionID, func(a *SessionActor) bool { return a.Interrupt(msg) }); !ok {
		msg.finish(TurnResult{Status: TurnStopped})
		m.keepUnsent(sessionID, msg)
	}
}

// keepUnsent records a message that someone sent while the server was already stopping.
func (m *Manager) keepUnsent(sessionID uuid.UUID, msg QueuedMessage) {
	if m.isClosed() && msg.fromPerson() {
		newSessionActor(m, sessionID).appendUnsent(msg)
	}
}

// Release sends a session's messages that Stop put on hold. A session without an actor holds none.
func (m *Manager) Release(sessionID uuid.UUID) {
	if a := m.lookup(sessionID); a != nil {
		a.Release()
	}
}

// Rewind stops the session and takes back a user message with everything after it.
func (m *Manager) Rewind(ctx context.Context, sessionID uuid.UUID, seq int64) error {
	var err error
	m.dispatch(sessionID, func(a *SessionActor) bool {
		a.Stop()
		a.turnMu.Lock()
		defer a.turnMu.Unlock()
		if a.isClosed() {
			return false
		}
		err = m.store.Rewind(ctx, sessionID, seq)
		return true
	})
	return err
}

// UndoChange takes back one file edit and remembers it, so the agent is told with the next message.
func (m *Manager) UndoChange(ctx context.Context, sessionID uuid.UUID, seq int64, c tools.FileChange) error {
	if err := m.tools.Undo(c); err != nil {
		return err
	}
	m.Actor(sessionID).observer.Forget(c.Path)
	_, err := m.store.AppendEvent(ctx, sessionID, store.EventInput{
		Kind: store.KindFileUndo, Source: SourceWeb, Payload: map[string]any{"path": c.Path, "seq": seq},
	})
	return err
}

// FileAction runs a plugin page's action on a file of the session. What it changes is kept like the agent's own edits,
// and the agent is told with the next message.
func (m *Manager) FileAction(ctx context.Context, sess *store.Session, spec config.ToolSpec, path, version string, args json.RawMessage, env []string) (string, error) {
	text, change, err := m.tools.RunFileAction(ctx, sess.WorkspacePath, spec, path, version, args, env)
	if change == nil {
		return text, err
	}
	m.Actor(sess.ID).observer.Forget(path)
	_, recordErr := m.store.AppendEvent(context.WithoutCancel(ctx), sess.ID, store.EventInput{
		Kind: store.KindFileEdit, Source: SourceWeb, Payload: map[string]any{"path": path, "change": change},
	})
	return text, errors.Join(err, recordErr)
}

// Jobs lists a session's background commands and coding agent runs.
func (m *Manager) Jobs(sessionID uuid.UUID) []tools.JobInfo { return m.tools.Jobs.List(sessionID) }

// RunningJobs counts the background jobs of all sessions that have not ended.
func (m *Manager) RunningJobs() int { return m.tools.Jobs.Running() }

func (m *Manager) KillJob(sessionID uuid.UUID, id string) error {
	return m.tools.Jobs.Kill(sessionID, id)
}

func (m *Manager) Stop(sessionID uuid.UUID) {
	m.helpers.stop(sessionID)
	if a := m.lookup(sessionID); a != nil {
		a.Stop()
	}
}

// Delete ends everything a session has running: its turn, subagents, jobs, and browser.
func (m *Manager) Delete(sessionID uuid.UUID) {
	m.mu.Lock()
	m.deleting[sessionID] = struct{}{}
	defer func() {
		m.mu.Lock()
		delete(m.deleting, sessionID)
		m.mu.Unlock()
	}()
	a, ok := m.actors[sessionID]
	if ok {
		delete(m.actors, sessionID)
	}
	m.mu.Unlock()
	m.helpers.stop(sessionID)
	if ok {
		a.Shutdown()
	}
	// The turn is over, so nothing below can start again.
	children, _ := m.store.ChildSessions(context.Background(), sessionID)
	for _, c := range children {
		m.Delete(c.ID)
	}
	m.tools.Jobs.KillSession(sessionID)
	m.tools.Computers.RevokeSession(sessionID.String())
	m.tools.CloseBrowser(sessionID)
	m.tools.ForgetSession(sessionID)
	m.revokeGrants(sessionID)
}

func (m *Manager) Compact(ctx context.Context, sessionID uuid.UUID) error {
	var err error
	m.dispatch(sessionID, func(a *SessionActor) bool {
		var ok bool
		ok, err = a.compact(ctx)
		return ok
	})
	return err
}

// anyBusy reports whether any session actor currently has a turn in flight.
func (m *Manager) anyBusy() bool {
	m.mu.Lock()
	actors := make([]*SessionActor, 0, len(m.actors))
	for _, a := range m.actors {
		actors = append(actors, a)
	}
	m.mu.Unlock()
	for _, a := range actors {
		if a.IsBusy() {
			return true
		}
	}
	return false
}

// WarmSession asynchronously primes the session's model endpoint KV cache with its frozen request header
// so the user's first message does not pay full prefill latency. Only runs for self-hosted/custom endpoints
// and skips if any turn is currently active to avoid evicting an in-use KV cache slot.
func (m *Manager) WarmSession(sess *store.Session) {
	if sess == nil || sess.RequestHeader == nil || m.llm == nil || m.anyBusy() {
		return
	}
	_, model, err := m.cfg.SessionModel(sess.ModelAlias)
	if err != nil {
		return
	}
	req := llm.ChatRequest{
		Endpoint:     model.Endpoint,
		Model:        model.Model,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Effort:       sess.Effort,
	}
	hash := sess.RequestHeader.HeaderHash
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		m.llm.WarmPrefix(ctx, req, hash)
	}()
}

func (m *Manager) ReloadTools(ctx context.Context, sessionID uuid.UUID) (*config.RequestHeader, error) {
	header, err := m.cfg.Snapshot()
	if err != nil {
		return nil, err
	}
	if err := m.store.UpdateSessionHeader(ctx, sessionID, header); err != nil {
		return nil, err
	}
	_, _ = m.store.AppendEvent(ctx, sessionID, store.EventInput{
		Kind:       store.KindSystemNotice,
		Source:     "system",
		Payload:    map[string]any{"message": "Reloaded system prompt and tools.", "header_hash": header.HeaderHash},
		SearchText: "Reloaded system prompt and tools",
	})
	return header, nil
}
