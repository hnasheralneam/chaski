package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"chaski/internal/store"

	"github.com/google/uuid"
)

type scopedTokenContextKey struct{}

func withScopedToken(ctx context.Context, tok *store.SessionToken) context.Context {
	return context.WithValue(ctx, scopedTokenContextKey{}, tok)
}

func scopedTokenFromContext(ctx context.Context) (*store.SessionToken, bool) {
	tok, ok := ctx.Value(scopedTokenContextKey{}).(*store.SessionToken)
	return tok, ok && tok != nil
}

// matchScopedSessionToken allows a valid scoped session token strictly on POST /api/sessions/{id}/messages
// where {id} matches the token's session_id.
func (s *Server) matchScopedSessionToken(r *http.Request) (*store.SessionToken, bool) {
	if r.Method != http.MethodPost {
		return nil, false
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer chk_st_") {
		return nil, false
	}
	path := r.URL.Path
	if !strings.HasPrefix(path, "/api/sessions/") || !strings.HasSuffix(path, "/messages") {
		return nil, false
	}
	rawID := strings.TrimSuffix(strings.TrimPrefix(path, "/api/sessions/"), "/messages")
	sessID, err := uuid.Parse(rawID)
	if err != nil {
		return nil, false
	}
	rawTok := strings.TrimPrefix(auth, "Bearer ")
	tok, err := s.store.LookupSessionToken(r.Context(), rawTok)
	if err != nil || tok.SessionID != sessID {
		return nil, false
	}
	return tok, true
}

func (s *Server) handleCreateSessionToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetSessionMeta(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	var body struct {
		Label     string     `json:"label"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err.Error() != "EOF" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if body.ExpiresAt != nil && !body.ExpiresAt.After(time.Now()) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expires_at must be in the future"})
		return
	}
	tok, raw, err := s.store.CreateSessionToken(r.Context(), id, strings.TrimSpace(body.Label), body.ExpiresAt)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": raw, "meta": tok})
}

func (s *Server) handleListSessionTokens(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetSessionMeta(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	tokens, err := s.store.ListSessionTokens(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if tokens == nil {
		tokens = []store.SessionToken{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleRevokeSessionToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tid, err := uuid.Parse(r.PathValue("tid"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid token id"})
		return
	}
	if err := s.store.RevokeSessionToken(r.Context(), id, tid); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
