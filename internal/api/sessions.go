package api

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/compaction"
	"chaski/internal/llm"
	"chaski/internal/store"
)

const (
	defaultSessionsLimit = 100
	maxSessionsLimit     = 500
	maxSessionBodyBytes  = 64 << 10
	maxSessionTitleRunes = 500
)

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	includeArchived := q.Get("include_archived") == "true"
	limit := defaultSessionsLimit
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		limit = min(v, maxSessionsLimit)
	}
	offset := 0
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v > 0 {
		offset = v
	}
	sessions, err := s.store.ListSessionsPage(r.Context(), limit, offset, includeArchived)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.agent.MarkSubagentsWorking(sessions)
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "approvals": s.pendingApprovals(r, sessions)})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title        string              `json:"title"`
		ModelAlias   string              `json:"model_alias"`
		Workspace    string              `json:"workspace_path"`
		Effort       string              `json:"effort"`
		Approval     string              `json:"approval"`
		LocalFolders []store.LocalFolder `json:"local_folders"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSessionBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len([]rune(body.Title)) > maxSessionTitleRunes {
		writeErr(w, http.StatusBadRequest, errors.New("title must be 500 characters or fewer"))
		return
	}
	alias, _, err := s.cfg.ResolveModel(body.ModelAlias)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	workspace, err := s.workspacePath(body.Workspace)
	if err == nil {
		err = validateOptions(body.Approval, body.Effort)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	header, err := s.cfg.Snapshot()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	sess, err := s.store.CreateSession(r.Context(), store.NewSession{
		Title: body.Title, ModelAlias: alias, WorkspacePath: workspace, Header: header, Effort: body.Effort, Approval: body.Approval,
		LocalFolders: normalizeLocalFolders(body.LocalFolders),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.agent.WarmSession(sess)
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	around, _ := strconv.ParseInt(r.URL.Query().Get("around"), 10, 64)

	// A client that already holds part of the log receives only what is newer, and the fetch does only what that needs.
	if after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64); after > 0 {
		s.handleSessionDelta(w, r, id, after)
		return
	}

	// Fast path: loading an older page of history as the user scrolls up.
	if before > 0 {
		if _, err := s.store.GetSessionMeta(ctx, id); err != nil {
			writeStoreErr(w, err)
			return
		}
		events, err := s.store.ListEvents(ctx, id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if limit <= 0 {
			limit = 150
		}
		page, hasMore := sliceEvents(events, limit, before, 0)
		writeDetail(w, page, map[string]any{"has_more": hasMore})
		return
	}

	sess, err := s.store.GetSession(ctx, id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	var (
		wg          sync.WaitGroup
		events      []store.Event
		eventsErr   error
		children    []store.Session
		childrenErr error
		outdated    bool
	)
	wg.Go(func() { events, eventsErr = s.store.ListEvents(ctx, id) })
	wg.Go(func() { children, childrenErr = s.store.ChildSessions(ctx, id) })
	wg.Go(func() { outdated = s.headerOutdated(&sess.SessionMeta) })
	wg.Wait()
	if eventsErr != nil {
		writeErr(w, http.StatusInternalServerError, eventsErr)
		return
	}
	if childrenErr != nil {
		writeErr(w, http.StatusInternalServerError, childrenErr)
		return
	}
	stats := compaction.Measure(events, store.BuildSurface(events), compaction.HeaderTokens(sess.RequestHeader))
	lastSeq := int64(0)
	if len(events) > 0 {
		lastSeq = events[len(events)-1].Seq
	}
	hash := ""
	if sess.RequestHeader != nil {
		hash = sess.RequestHeader.HeaderHash
		s.stats.putHeader(hash, compaction.HeaderTokens(sess.RequestHeader))
	}
	s.stats.put(id, lastSeq, hash, stats)
	alias, modelCfg, err := s.cfg.SessionModel(sess.ModelAlias)
	if err == nil {
		sess.ModelAlias = alias // the model the next message goes to
	}

	// Opening the session counts as having read it.
	if err := s.markSeen(ctx, id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	sess.SeenAt = &now
	hasMore := false
	if limit > 0 {
		events, hasMore = sliceEvents(events, limit, 0, around)
	}
	if len(events) == 0 {
		s.agent.WarmSession(sess)
	}
	if sess.RequestHeader != nil && r.URL.Query().Get("header") == sess.RequestHeader.HeaderHash {
		sess.RequestHeader = nil
	}

	writeDetail(w, events, map[string]any{
		"session":       sess,
		"queue":         s.agent.ListQueue(id),
		"token_stats":   stats,
		"context_limit": modelCfg.ContextWindow,
		"effort_levels": s.agent.EffortLevels(modelCfg.Endpoint, modelCfg.Model),
		"children":      children,
		"jobs":          s.agent.Jobs(id),
		"approvals":     s.agent.Approvals(id),
		"has_more":      hasMore,

		"header_outdated": outdated,
	})
}

// sliceEvents returns a page of active (non-rewound) events aligned to a user/message turn boundary.
func sliceEvents(events []store.Event, limit int, before, around int64) ([]store.Event, bool) {
	active := store.ActiveEvents(events)
	if before > 0 {
		end := sort.Search(len(active), func(i int) bool { return active[i].Seq >= before })
		active = active[:end]
	}
	if limit <= 0 || len(active) <= limit {
		return active, false
	}
	start := len(active) - limit
	if around > 0 {
		idx := sort.Search(len(active), func(i int) bool { return active[i].Seq >= around })
		if idx < start {
			start = max(0, idx-20)
		}
	}
	// Align to the start of the turn when nearby so no tool call or assistant message is split from its user message.
	// Cap the walkback so a single giant turn does not bypass pagination and load 1k+ events at once.
	minStart := max(0, start-limit)
	aligned := start
	for aligned > minStart && active[aligned].Kind != store.KindUserMessage {
		aligned--
	}
	if active[aligned].Kind == store.KindUserMessage {
		start = aligned
	} else {
		// Fall back to the nearest assistant/user boundary forward so we don't start on an orphaned tool result.
		for start < len(active)-1 && active[start].Kind != store.KindUserMessage && active[start].Kind != store.KindAssistantMessage {
			start++
		}
	}
	return active[start:], start > 0
}

// headerOutdated reports whether reloading would change the session's prompt or tools.
// Subagents have their own tool set and cannot be reloaded.
func (s *Server) headerOutdated(sess *store.SessionMeta) bool {
	if sess.ParentID != nil || !sess.HasHeader {
		return false
	}
	latest, err := s.cfg.Snapshot()
	return err == nil && latest.HeaderHash != sess.HeaderHash
}

// writeDetail sends a session event by event, because a long one would take several times its size in memory at once.
func writeDetail(w http.ResponseWriter, events []store.Event, rest map[string]any) {
	head, err := json.Marshal(rest)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	out := bufio.NewWriterSize(w, 32<<10)
	enc := json.NewEncoder(out)
	_, _ = out.Write(head[:len(head)-1])
	_, _ = out.WriteString(`,"events":[`)
	for i := range events {
		if i > 0 {
			_ = out.WriteByte(',')
		}
		if enc.Encode(&events[i]) != nil {
			return // the client is gone
		}
	}
	_, _ = out.WriteString("]}")
	_ = out.Flush()
}

// handleEventRequest returns the model request behind an assistant message, rebuilt from the events before it.
func (s *Server) handleEventRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if sess.RequestHeader == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session has no request header"})
		return
	}
	events, err := s.store.ReadEventsRange(r.Context(), id, 1, seq, store.MaxEventsRangeLimit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if len(events) == 0 || events[len(events)-1].Seq != seq || events[len(events)-1].Kind != store.KindAssistantMessage {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no model request belongs to this event"})
		return
	}
	var sent struct {
		Model      string `json:"model"`
		Effort     string `json:"effort"`
		HeaderHash string `json:"header_hash"`
	}
	_ = json.Unmarshal(events[len(events)-1].Payload, &sent)
	body, err := llm.BuildRequest(llm.ChatRequest{
		Model:        sent.Model,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Messages:     store.BuildSurface(events[:len(events)-1]).Messages,
		Effort:       sent.Effort,
	}, func(a store.Attachment) (string, error) { return "/api/blobs/" + a.SHA256, nil })
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request":      json.RawMessage(body),
		"header_exact": sent.HeaderHash == sess.RequestHeader.HeaderHash,
	})
}

func (s *Server) handlePatchSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Title      string  `json:"title"`
		ModelAlias string  `json:"model_alias"`
		Archived   *bool   `json:"archived"`
		Pinned     *bool   `json:"pinned"`
		Effort     *string `json:"effort"`
		Approval   string  `json:"approval"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Title != "" {
		if err := s.store.UpdateSessionTitle(r.Context(), id, body.Title); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.ModelAlias != "" || body.Approval != "" || body.Effort != nil {
		effort := ""
		if body.Effort != nil {
			effort = *body.Effort
		}
		modelAlias := body.ModelAlias
		var err error
		if modelAlias != "" {
			modelAlias, _, err = s.cfg.ResolveModel(modelAlias)
		}
		if err == nil {
			err = validateOptions(body.Approval, effort)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := s.store.UpdateSessionOptions(r.Context(), id, modelAlias, body.Approval, body.Effort); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.Pinned != nil {
		if err := s.store.SetSessionPinned(r.Context(), id, *body.Pinned); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.Archived != nil {
		if *body.Archived {
			s.agent.Stop(id)
		}
		if err := s.store.SetSessionArchived(r.Context(), id, *body.Archived); err != nil {
			writeStoreErr(w, err)
			return
		}
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	s.agent.Delete(id)
	if err := s.store.DeleteSession(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Text          string             `json:"text"`
		Mode          string             `json:"mode"`
		Attachments   []store.Attachment `json:"attachments"`
		NotifyDiscord bool               `json:"notify_discord"`
		// ReplaceSeq takes back an earlier user message, and everything after it, before sending.
		ReplaceSeq int64 `json:"replace_seq"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if strings.TrimSpace(body.Text) == "" && len(body.Attachments) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	source := agent.SourceWeb
	scopedTok, isScoped := scopedTokenFromContext(r.Context())
	if !isScoped && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer chk_st_") {
		if tok, ok := s.matchScopedSessionToken(r); ok {
			scopedTok, isScoped = tok, true
		}
	}
	if isScoped {
		source = agent.SourceExternal
		if body.ReplaceSeq > 0 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "scoped tokens cannot replace messages"})
			return
		}
	}
	meta, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if meta.Hidden {
		if err := s.store.ShowSession(r.Context(), id); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.ReplaceSeq > 0 {
		if err := s.agent.Rewind(r.Context(), id, body.ReplaceSeq); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	if body.NotifyDiscord && s.discord != nil && (meta.DiscordThreadID == nil || *meta.DiscordThreadID == "") {
		label := "External"
		if scopedTok != nil && scopedTok.Label != "" {
			label = scopedTok.Label
		}
		_, _ = s.discord.Notify(r.Context(), &id, "**"+label+":** "+body.Text)
	}
	// A replacement goes ahead of messages that were already waiting, as the original did.
	if body.Mode == "interrupt" || body.ReplaceSeq > 0 {
		s.agent.Interrupt(id, body.Text, source, body.Attachments...)
		writeJSON(w, http.StatusAccepted, map[string]string{"mode": "interrupt", "source": source})
		return
	}
	if body.Mode == "steer" {
		q := s.agent.Steer(id, body.Text, source, body.Attachments...)
		writeJSON(w, http.StatusAccepted, map[string]any{"mode": "steer", "source": source, "queued": q})
		return
	}
	q := s.agent.Queue(id, body.Text, source, body.Attachments...)
	writeJSON(w, http.StatusAccepted, map[string]any{"mode": "queue", "source": source, "queued": q})
}
