package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

// handleUpload stores the request body as an attachment named by ?name=.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	at, err := s.blobs.ReceiveFrom(r.Context(), r.Body, r.URL.Query().Get("name"))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("files can be up to 100 MB"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, at)
}

// handleBlob serves conversation images. Other blobs hold file contents and are not served.
func (s *Server) handleBlob(w http.ResponseWriter, r *http.Request) {
	data, err := s.blobs.Read(r.PathValue("sha"))
	kind := http.DetectContentType(data)
	if err != nil || (kind != "image/png" && kind != "image/jpeg") {
		writeErr(w, http.StatusNotFound, errors.New("image not found"))
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(data)
}

type changeEntry struct {
	SessionID uuid.UUID `json:"session_id"`
	Seq       int64     `json:"seq"`
	CreatedAt time.Time `json:"created_at"`
	Undone    bool      `json:"undone"`
	tools.FileChange
}

// changes lists the file edits of a session and its subagents, oldest first.
func (s *Server) changes(r *http.Request, id uuid.UUID) ([]changeEntry, error) {
	ids := []uuid.UUID{id}
	children, err := s.store.ChildSessions(r.Context(), id)
	if err != nil {
		return nil, err
	}
	for _, c := range children {
		ids = append(ids, c.ID)
	}
	out := []changeEntry{}
	for _, sid := range ids {
		events, err := s.store.ListEvents(r.Context(), sid)
		if err != nil {
			return nil, err
		}
		undone := map[int64]bool{}
		start := len(out)
		for _, ev := range events {
			var p struct {
				Change *tools.FileChange `json:"change"`
				Seq    int64             `json:"seq"`
			}
			if ev.Kind != store.KindToolResult && ev.Kind != store.KindFileUndo && ev.Kind != store.KindFileEdit {
				continue
			}
			if json.Unmarshal(ev.Payload, &p) != nil {
				continue
			}
			if ev.Kind == store.KindFileUndo {
				undone[p.Seq] = true
			} else if p.Change != nil {
				out = append(out, changeEntry{SessionID: sid, Seq: ev.Seq, CreatedAt: ev.CreatedAt, FileChange: *p.Change})
			}
		}
		for i := start; i < len(out); i++ {
			out[i].Undone = undone[out[i].Seq]
		}
	}
	slices.SortStableFunc(out, func(a, b changeEntry) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (s *Server) handleChanges(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := s.changes(r, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": list})
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	list, err := s.changes(r, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	i := slices.IndexFunc(list, func(c changeEntry) bool { return c.SessionID == id && c.Seq == seq && !c.Undone })
	if i < 0 {
		writeErr(w, http.StatusNotFound, errors.New("there is no such edit to undo"))
		return
	}
	switch err := s.agent.UndoChange(r.Context(), id, seq, list[i].FileChange); {
	case errors.Is(err, tools.ErrChangedSince), errors.Is(err, fs.ErrNotExist):
		writeErr(w, http.StatusConflict, tools.ErrChangedSince)
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err)
	default:
		writeOK(w)
	}
}

// sessionFile finds the file that ?path= names: one in the session's folder, one the session changed, or one that was
// attached to it. It answers the request itself when there is none.
func (s *Server) sessionFile(w http.ResponseWriter, r *http.Request, id uuid.UUID) (*store.Session, string, bool) {
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return nil, "", false
	}
	path := expandHome(r.URL.Query().Get("path"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(sess.WorkspacePath, path)
	}
	path = filepath.Clean(path)
	if tools.Within(sess.WorkspacePath, path) {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			// Models often leave out the folder of an image they show.
			if near, _ := tools.NearImage(sess.WorkspacePath, path); near != "" {
				path = near
			} else {
				writeErr(w, http.StatusNotFound, fmt.Errorf("there is no file %s in the session's folder", r.URL.Query().Get("path")))
				return nil, "", false
			}
		}
	}
	if !inside(sess.WorkspacePath, path) {
		known, err := s.attached(r, id, path)
		if err == nil && !known {
			var list []changeEntry
			list, err = s.changes(r, id)
			known = slices.ContainsFunc(list, func(c changeEntry) bool { return c.Path == path })
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return nil, "", false
		}
		if !known {
			writeErr(w, http.StatusForbidden, errors.New("only files in the session's folder can be downloaded"))
			return nil, "", false
		}
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		writeErr(w, http.StatusNotFound, errors.New("file not found"))
		return nil, "", false
	}
	return sess, path, true
}

// attached reports whether a message of the session came with the upload at path.
func (s *Server) attached(r *http.Request, id uuid.UUID, path string) (bool, error) {
	events, err := s.store.ListEvents(r.Context(), id)
	if err != nil {
		return false, err
	}
	for _, ev := range events {
		var p struct {
			Attachments []store.Attachment `json:"attachments"`
		}
		if ev.Kind == store.KindUserMessage && json.Unmarshal(ev.Payload, &p) == nil &&
			slices.ContainsFunc(p.Attachments, func(a store.Attachment) bool { return a.Path != "" && a.Path == path }) {
			return true, nil
		}
	}
	return false, nil
}

// handleDownload sends a file of the session as a download. Its ETag is the version that changes to it can name.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	_, path, ok := s.sessionFile(w, r, id)
	if !ok {
		return
	}
	if info, err := os.Stat(path); err == nil {
		w.Header().Set("ETag", `"`+tools.FileVersion(info)+`"`)
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(path)}))
	w.Header().Set("Content-Type", imageType(path))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox") // An SVG can hold scripts.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

// imageType returns the type of an image that messages can show, and a generic type for any other file.
func imageType(path string) string {
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		switch kind := http.DetectContentType(head[:n]); kind {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			return kind
		}
		if strings.EqualFold(filepath.Ext(path), ".svg") {
			return "image/svg+xml"
		}
	}
	return "application/octet-stream"
}

// inside reports whether path is in dir once symbolic links are resolved.
func inside(dir, path string) bool {
	dir, err1 := filepath.EvalSymlinks(dir)
	path, err2 := filepath.EvalSymlinks(path)
	rel, err3 := filepath.Rel(dir, path)
	return err1 == nil && err2 == nil && err3 == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// handleFolders lists the folders inside ?path=, for choosing a session's workspace.
func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) {
	path := expandHome(r.URL.Query().Get("path"))
	if path == "" {
		path = expandHome("~")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("that folder cannot be opened"))
		return
	}
	names := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": filepath.Clean(path), "parent": filepath.Dir(filepath.Clean(path)), "folders": names, "default": s.cfg.Workspace.Path,
	})
}
