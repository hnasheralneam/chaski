package api

import (
	"errors"
	"log"
	"mime"
	"net/http"

	"chaski/internal/backup"
)

const backupImportPath = "/api/backup/import"

// handleBackupStatus tells the page that started an import how it went, once Chaski is back.
func (s *Server) handleBackupStatus(w http.ResponseWriter, _ *http.Request) {
	last, err := backup.LastResult(s.home)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"last_import": last})
}

type countingWriter struct {
	http.ResponseWriter
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	return n, err
}

func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": backup.FileName()}))
	c := &countingWriter{ResponseWriter: w}
	err := backup.Export(r.Context(), c, s.cfg, s.store, s.home, s.version)
	if err == nil {
		return
	}
	if c.n == 0 {
		h.Del("Content-Disposition")
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if r.Context().Err() == nil {
		log.Printf("export backup: %v", err)
	}
	panic(http.ErrAbortHandler) // so that the browser reports a failed download, not a short file
}

// handleBackupImport takes the zip file as the request body, and restarts Chaski to put it in place.
func (s *Server) handleBackupImport(w http.ResponseWriter, r *http.Request) {
	if s.restart == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("this Chaski cannot restart itself; use chaski import"))
		return
	}
	if !s.importing.CompareAndSwap(false, true) {
		writeErr(w, http.StatusConflict, errors.New("an import is already under way"))
		return
	}
	if err := backup.Stage(r.Body, s.cfg, s.home); err != nil {
		s.importing.Store(false)
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	s.restart()
}
