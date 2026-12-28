package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

func (m *Manager) serverSession(ctx context.Context, serverID uuid.UUID) (httpBase, token string, err error) {
	srv, err := m.store.GetPeerServer(ctx, serverID)
	if err != nil {
		return "", "", err
	}
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return "", "", errors.New("server is not connected")
	}
	sc.mu.RLock()
	tok := sc.token
	sc.mu.RUnlock()
	if tok == "" {
		return "", "", errors.New("server session not ready")
	}
	return wsToHTTP(srv.URL), tok, nil
}

func (m *Manager) UploadAttachment(ctx context.Context, serverID uuid.UUID, filename, contentType string, data []byte) (store.PeerAttachment, error) {
	httpBase, tok, err := m.serverSession(ctx, serverID)
	if err != nil {
		return store.PeerAttachment{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpBase+"/v1/attachments", bytes.NewReader(data))
	if err != nil {
		return store.PeerAttachment{}, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Filename", filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return store.PeerAttachment{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return store.PeerAttachment{}, fmt.Errorf("upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var att store.PeerAttachment
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&att); err != nil {
		return store.PeerAttachment{}, err
	}
	return att, nil
}

func validAttachmentID(id string) bool {
	if id == "" || strings.Contains(id, "..") {
		return false
	}
	return !strings.ContainsAny(id, `/\?#`)
}

func (m *Manager) DownloadAttachment(ctx context.Context, serverID uuid.UUID, attID string) (data []byte, contentType, disposition string, err error) {
	if !validAttachmentID(attID) {
		return nil, "", "", errors.New("invalid attachment id")
	}
	httpBase, tok, err := m.serverSession(ctx, serverID)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpBase+"/v1/attachments/"+url.PathEscape(attID), nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("attachment not found (%d)", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 11<<20))
	return data, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), err
}
