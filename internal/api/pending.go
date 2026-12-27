package api

import (
	"net/http"
	"slices"

	"chaski/internal/agent"
	"chaski/internal/store"
)

type pendingApproval struct {
	*agent.Approval
	Title string `json:"title"`
}

// pendingApprovals names the session of each request, which may be a scheduled run that the list leaves out.
func (s *Server) pendingApprovals(r *http.Request, listed []store.Session) []pendingApproval {
	out := []pendingApproval{}
	for _, req := range s.agent.PendingApprovals() {
		p := pendingApproval{Approval: req}
		if i := slices.IndexFunc(listed, func(l store.Session) bool { return l.ID == req.RootID }); i >= 0 {
			p.Title = listed[i].Title
		} else if root, err := s.store.GetSessionMeta(r.Context(), req.RootID); err == nil {
			p.Title = root.Title
		}
		out = append(out, p)
	}
	return out
}
