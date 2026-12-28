package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chaski/internal/team"
	"chaski/internal/wiki"
)

// Page names with a slash are shared pages, kept by the enterprise relay. Their revisions stand in for commits.
const revisionPrefix = "rev-"

type sharedSpace struct {
	team.Space
	Pages []string `json:"pages"`
}

func (s *Server) handleWikiList(w http.ResponseWriter, r *http.Request) {
	pages, err := s.wiki.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"pages": pages}
	if s.team != nil {
		if spaces := s.team.Info().Spaces; len(spaces) > 0 {
			all, err := s.team.Pages(r.Context(), "")
			if err != nil { // the personal pages still work
				out["shared_error"] = err.Error()
			}
			shared := make([]sharedSpace, 0, len(spaces))
			for _, sp := range spaces {
				list := []string{}
				for _, p := range all {
					if p.Space == sp.Slug {
						list = append(list, p.Slug)
					}
				}
				shared = append(shared, sharedSpace{sp, list})
			}
			out["shared"] = shared
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleWikiRead(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if team.IsRef(slug) {
		p, err := s.team.Read(r.Context(), slug)
		if err != nil {
			writeErr(w, team.Status(err), err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"slug": slug, "content": p.Content, "version": p.Version, "updated_by": p.UpdatedBy, "updated_at": p.UpdatedAt})
		return
	}
	content, err := s.wiki.Read(slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"slug": slug, "content": content})
}

var errWikiChanged = errors.New("this page has changed since you opened it. Copy your text, then open the page again")

func (s *Server) handleWikiWrite(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var body struct {
		Content string `json:"content"`
		Version int    `json:"version"` // of the shared page the edit started from
		// Base is the text of the personal page the edit started from. Without it the page is replaced as it is.
		Base *string `json:"base"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if team.IsRef(slug) {
		p, err := s.team.Write(r.Context(), slug, body.Content, body.Version, team.Person)
		if err != nil {
			writeErr(w, team.Status(err), err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": p.Version, "updated_by": p.UpdatedBy, "updated_at": p.UpdatedAt})
		return
	}
	err := s.wiki.Update(slug, func(current string, _ bool) (string, error) {
		if body.Base != nil && current != *body.Base {
			return "", errWikiChanged
		}
		return body.Content, nil
	})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errWikiChanged) {
			status = http.StatusConflict
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWikiDelete(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if team.IsRef(slug) {
		if err := s.team.Delete(r.Context(), slug, team.Person); err != nil {
			writeErr(w, team.Status(err), err)
			return
		}
	} else if err := s.wiki.Delete(slug); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWikiHistory(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !team.IsRef(slug) {
		commits, err := s.wiki.History(slug, 30)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"commits": append([]wiki.Commit{}, commits...)})
		return
	}
	revs, err := s.team.History(r.Context(), slug)
	if err != nil {
		writeErr(w, team.Status(err), err)
		return
	}
	commits := make([]wiki.Commit, 0, len(revs))
	for _, rev := range revs {
		who, what := rev.Author, "edited"
		if rev.ByAgent {
			who += "'s Chaski"
		}
		if rev.Deleted {
			what = "deleted"
		}
		commits = append(commits, wiki.Commit{
			Hash: revisionPrefix + strconv.FormatInt(rev.ID, 10), Date: rev.CreatedAt.Format(time.RFC3339),
			Message: fmt.Sprintf("%s %s (version %d)", who, what, rev.Version),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": commits})
}

func (s *Server) handleWikiDiff(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	raw, shared := strings.CutPrefix(hash, revisionPrefix)
	if !shared {
		diff, err := s.wiki.Diff(hash)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
		return
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rev, err := s.team.Revision(r.Context(), id)
	if err != nil {
		writeErr(w, team.Status(err), err)
		return
	}
	diff, err := wiki.DiffText(rev.Previous, rev.Content)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}
