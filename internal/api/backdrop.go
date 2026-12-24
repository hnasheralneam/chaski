package api

import (
	"errors"
	"net/http"

	"chaski/internal/backdrop"
)

// handleBackdrop picks a random start page picture from ?source=, other than ?not=.
func (s *Server) handleBackdrop(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := s.backdrops.Random(r.Context(), q.Get("source"), q.Get("not"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleBackdropImage(w http.ResponseWriter, r *http.Request) {
	data, kind, err := s.backdrops.Image(r.Context(), r.PathValue("id"))
	if errors.Is(err, backdrop.ErrUnknown) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	_, _ = w.Write(data)
}
