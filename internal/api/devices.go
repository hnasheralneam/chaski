package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"chaski/internal/device"
	"chaski/internal/store"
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
	folders := r.URL.Query().Get("folders") == "1"
	hub := s.agent.Computers()
	if hub.Closed() {
		http.Error(w, "desktop server shutting down", http.StatusServiceUnavailable)
		return
	}
	var upgrade websocket.Upgrader
	conn, err := upgrade.Upgrade(w, r, nil)
	if err == nil {
		hub.ServeClientWithFolders(device.New(conn), name, clientID, autoGrant, preApproved, folders)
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

func (s *Server) deviceForFolderRequest(w http.ResponseWriter, r *http.Request) *device.Computer {
	ref := strings.TrimSpace(r.PathValue("device"))
	hub := s.agent.Computers()
	c := hub.Find(ref)
	if c == nil {
		c = hub.FindByClientID(ref)
	}
	if c == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "that computer is not connected right now"})
		return nil
	}
	if !c.SupportsFolders() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "update the Chaski desktop app to open folders on this computer"})
		return nil
	}
	return c
}

func (s *Server) pickDeviceFolder(w http.ResponseWriter, r *http.Request) {
	c := s.deviceForFolderRequest(w, r)
	if c == nil {
		return
	}
	var in struct {
		Initial string `json:"initial"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)
	}
	res, err := c.PickFolder(r.Context(), strings.TrimSpace(in.Initial))
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if res.Cancelled || strings.TrimSpace(res.Path) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cancelled":     false,
		"path":          device.CleanRemotePath(res.Path),
		"client_id":     c.ClientID,
		"computer_name": c.Name,
		"device_id":     c.ID,
	})
}

func (s *Server) listDeviceDir(w http.ResponseWriter, r *http.Request) {
	c := s.deviceForFolderRequest(w, r)
	if c == nil {
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if !device.IsAbsPath(path) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "an absolute folder path is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	listing, err := c.ListDir(ctx, path)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

func (s *Server) readDeviceFile(w http.ResponseWriter, r *http.Request) {
	c := s.deviceForFolderRequest(w, r)
	if c == nil {
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if !device.IsAbsPath(path) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "an absolute file path is required"})
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := c.ReadFile(ctx, device.FileReadRequest{Path: path, Offset: offset, Limit: limit})
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusOK, res)
}

func normalizeLocalFolders(in []store.LocalFolder) []store.LocalFolder {
	if len(in) == 0 {
		return nil
	}
	var out []store.LocalFolder
	for _, f := range in {
		f.ClientID = strings.TrimSpace(f.ClientID)
		f.ComputerName = strings.TrimSpace(f.ComputerName)
		f.Path = device.CleanRemotePath(f.Path)
		if f.ClientID == "" || !device.IsAbsPath(f.Path) {
			continue
		}
		exists := slices.ContainsFunc(out, func(existing store.LocalFolder) bool {
			return existing.ClientID == f.ClientID && device.WithinFolder(existing.Path, f.Path) && device.WithinFolder(f.Path, existing.Path)
		})
		if !exists {
			out = append(out, f)
		}
	}
	return out
}

func (s *Server) addSessionFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.LocalFolder
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.ComputerName = strings.TrimSpace(in.ComputerName)
	in.Path = device.CleanRemotePath(in.Path)
	if in.ClientID == "" || !device.IsAbsPath(in.Path) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "client_id and an absolute folder path are required"})
		return
	}
	if in.ComputerName == "" {
		if c := s.agent.Computers().FindByClientID(in.ClientID); c != nil {
			in.ComputerName = c.Name
		}
	}
	sess, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	next := normalizeLocalFolders(append(slices.Clone(sess.LocalFolders), in))
	if err := s.store.UpdateSessionLocalFolders(r.Context(), id, next); err != nil {
		writeStoreErr(w, err)
		return
	}
	updated, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) removeSessionFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	target := device.CleanRemotePath(r.URL.Query().Get("path"))
	if clientID == "" || target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "client_id and path are required"})
		return
	}
	sess, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	var next []store.LocalFolder
	for _, f := range sess.LocalFolders {
		if f.ClientID == clientID && device.WithinFolder(f.Path, target) && device.WithinFolder(target, f.Path) {
			continue
		}
		next = append(next, f)
	}
	if err := s.store.UpdateSessionLocalFolders(r.Context(), id, next); err != nil {
		writeStoreErr(w, err)
		return
	}
	updated, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
