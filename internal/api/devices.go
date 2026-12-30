package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"chaski/internal/device"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const pairAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
const pairTTL = 5 * time.Minute

type pairCode struct {
	code    string
	expires time.Time
}

var (
	pairMu    sync.Mutex
	pairCodes []pairCode
)

func normalizePairCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

func makePairCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, 8)
	for i, b := range raw {
		out[i] = pairAlphabet[int(b)%len(pairAlphabet)]
	}
	return string(out[:4]) + "-" + string(out[4:]), nil
}

func (s *Server) listDevices(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.agent.Computers().Connected())
}

func (s *Server) createDevicePair(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.AuthToken() == "" {
		http.Error(w, "Set an access token in Settings under System before pairing a computer.", http.StatusConflict)
		return
	}
	code, err := makePairCode()
	if err != nil {
		http.Error(w, "could not create pairing code", http.StatusInternalServerError)
		return
	}
	now := time.Now()
	pairMu.Lock()
	kept := pairCodes[:0]
	for _, p := range pairCodes {
		if p.expires.After(now) {
			kept = append(kept, p)
		}
	}
	pairCodes = append(kept, pairCode{code: normalizePairCode(code), expires: now.Add(pairTTL)})
	pairMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expires_in": int(pairTTL.Seconds())})
}

func (s *Server) exchangeDevicePair(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthToken() == "" || r.Header.Get("Origin") != "" {
		http.Error(w, "pairing unavailable", http.StatusForbidden)
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	want := normalizePairCode(in.Code)
	if len(want) != 8 {
		http.Error(w, "invalid pairing code", http.StatusBadRequest)
		return
	}
	now := time.Now()
	matched := false
	pairMu.Lock()
	kept := pairCodes[:0]
	for _, p := range pairCodes {
		if !p.expires.After(now) {
			continue
		}
		if !matched && subtle.ConstantTimeCompare([]byte(p.code), []byte(want)) == 1 {
			matched = true
			continue
		}
		kept = append(kept, p)
	}
	pairCodes = kept
	pairMu.Unlock()
	if !matched {
		http.Error(w, "pairing code expired or invalid", http.StatusForbidden)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": s.cfg.AuthToken()})
}

func (s *Server) connectDevice(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthToken() == "" || r.Header.Get("Origin") != "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || !s.isAuthorized(r) {
		http.Error(w, "desktop authentication required", http.StatusForbidden)
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" || len(name) > 200 {
		http.Error(w, "invalid computer name", http.StatusBadRequest)
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	if len(clientID) > 128 {
		clientID = clientID[:128]
	}
	autoGrant := r.URL.Query().Get("auto_grant") == "1"
	preApproved := autoGrant && r.URL.Query().Get("trusted") == "1"
	hub := s.agent.Computers()
	if hub.Closed() {
		http.Error(w, "desktop server shutting down", http.StatusServiceUnavailable)
		return
	}
	var upgrade websocket.Upgrader
	conn, err := upgrade.Upgrade(w, r, nil)
	if err == nil {
		hub.ServeClient(device.New(conn), name, clientID, autoGrant, preApproved)
	}
}

func (s *Server) sessionDevices(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid session", http.StatusBadRequest)
		return
	}
	session, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	// A subagent inherits the visible parent's computer grant. Its own jobs
	// still use the child session ID in the agent/tool execution context.
	deviceSession := id.String()
	if session.ParentID != nil {
		deviceSession = session.ParentID.String()
	}
	hub := s.agent.Computers()
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, hub.List(deviceSession))
		return
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("X-Chaski-Device") != "1" {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := hub.Access(r.Context(), r.PathValue("device"), deviceSession, session.Title, r.URL.Query().Get("enable") == "true"); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	}
	writeJSON(w, http.StatusOK, hub.List(deviceSession))
}
