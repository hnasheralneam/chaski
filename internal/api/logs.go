package api

import (
	"net/http"

	"chaski/internal/logs"
)

// handleLogs lists the server's recent problems, newest first.
func (s *Server) handleLogs(w http.ResponseWriter, _ *http.Request) {
	problems, path := []logs.Problem{}, ""
	if s.logs != nil {
		problems, path = s.logs.Problems()
	}
	writeJSON(w, http.StatusOK, map[string]any{"problems": problems, "path": path})
}
