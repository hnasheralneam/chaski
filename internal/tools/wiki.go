package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/store"
	"chaski/internal/team"

	"github.com/google/uuid"
)

const maxShownPage = 8 << 10

// seenPage is a shared page as one session knows it.
type seenPage struct {
	session uuid.UUID
	ref     string
}

// ForgetSession drops the shared wiki page versions a session was last known to have read.
func (r *Registry) ForgetSession(sessionID uuid.UUID) {
	r.seenPages.Range(func(key, _ any) bool {
		if p, ok := key.(seenPage); ok && p.session == sessionID {
			r.seenPages.Delete(key)
		}
		return true
	})
}

func (r *Registry) registerWikiTools() {
	type page struct {
		Slug      string `json:"slug"`
		Content   string `json:"content"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	r.Register("wiki_list", Typed(func(ctx context.Context, _ ExecContext, a struct {
		Query string `json:"query"`
	}) (Output, error) {
		return Text(r.listWiki(ctx, strings.TrimSpace(a.Query)))
	}))
	r.Register("wiki_search", Typed(func(ctx context.Context, _ ExecContext, a struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}) (Output, error) {
		return Text(r.searchWiki(ctx, strings.TrimSpace(a.Query), a.Limit))
	}))
	r.Register("wiki_read", Typed(func(ctx context.Context, ec ExecContext, a page) (Output, error) {
		if team.IsRef(a.Slug) {
			p, err := r.Team.Read(ctx, a.Slug)
			if err == nil {
				r.seenPages.Store(seenPage{ec.SessionID, p.Ref()}, p.Version)
			}
			return Text(p.Content, err)
		}
		content, err := r.wiki.Read(a.Slug)
		if err == nil {
			ec.Observer.Record(wikiKey(a.Slug), time.Time{}, blobs.Hash([]byte(content)))
		}
		return Text(content, r.explainMissingPage(a.Slug, err))
	}))
	r.Register("wiki_write", Typed(func(ctx context.Context, ec ExecContext, a page) (Output, error) {
		if team.IsRef(a.Slug) {
			// Based on what this session last read, so that it cannot overwrite what it has not seen.
			key := seenPage{ec.SessionID, strings.TrimSuffix(strings.TrimSpace(a.Slug), ".md")}
			version := 0
			if v, ok := r.seenPages.Load(key); ok {
				version = v.(int)
			}
			p, err := r.Team.Write(ctx, a.Slug, a.Content, version, team.Agent)
			if err == nil {
				r.seenPages.Store(key, p.Version)
			}
			return Text("updated shared wiki page "+a.Slug, err)
		}
		err := r.wiki.Update(a.Slug, func(current string, exists bool) (string, error) {
			if exists && current != a.Content && !sawPage(ec, a.Slug, current) {
				return "", unseenPage(ec, a.Slug, current)
			}
			return a.Content, nil
		})
		if err == nil {
			ec.Observer.Record(wikiKey(a.Slug), time.Time{}, blobs.Hash([]byte(a.Content)))
		}
		return Text("updated wiki/"+a.Slug+".md", err)
	}))
	r.Register("wiki_edit", Typed(func(ctx context.Context, ec ExecContext, a page) (Output, error) {
		if team.IsRef(a.Slug) {
			key := seenPage{ec.SessionID, strings.TrimSuffix(strings.TrimSpace(a.Slug), ".md")}
			p, err := r.Team.Edit(ctx, a.Slug, a.OldString, a.NewString, team.Agent)
			if err == nil {
				r.seenPages.Store(key, p.Version)
			}
			return Text("edited shared wiki page "+a.Slug, err)
		}
		var updatedHash string
		err := r.wiki.Update(a.Slug, func(current string, exists bool) (string, error) {
			switch count := strings.Count(current, a.OldString); {
			case !exists:
				return "", fs.ErrNotExist
			case a.OldString == "" || count == 0:
				return "", fmt.Errorf("old_string not found in wiki page %q", a.Slug)
			case count > 1:
				return "", fmt.Errorf("old_string matched %d times in wiki page %q; provide more context", count, a.Slug)
			}
			updated := strings.Replace(current, a.OldString, a.NewString, 1)
			if sawPage(ec, a.Slug, current) {
				updatedHash = blobs.Hash([]byte(updated))
			}
			return updated, nil
		})
		if err == nil && updatedHash != "" {
			ec.Observer.Record(wikiKey(a.Slug), time.Time{}, updatedHash)
		}
		return Text("edited wiki/"+a.Slug+".md", r.explainMissingPage(a.Slug, err))
	}))
	r.Register("wiki_delete", Typed(func(ctx context.Context, _ ExecContext, a page) (Output, error) {
		if team.IsRef(a.Slug) {
			return Text("deleted shared wiki page "+a.Slug, r.Team.Delete(ctx, a.Slug, team.Agent))
		}
		return Text("deleted wiki/"+a.Slug+".md", r.explainMissingPage(a.Slug, r.wiki.Delete(a.Slug)))
	}))
}

func wikiKey(slug string) string { return "wiki:" + strings.TrimSpace(strings.TrimSuffix(slug, ".md")) }

func sawPage(ec ExecContext, slug, current string) bool {
	o, ok := ec.Observer.Get(wikiKey(slug))
	return ok && o.SHA256 == blobs.Hash([]byte(current))
}

// unseenPage refuses to replace a page that the agent does not know, since that would lose what others wrote. It
// shows a short page at once, so the agent can merge without another call.
func unseenPage(ec ExecContext, slug, current string) error {
	if len(current) > maxShownPage {
		return fmt.Errorf("wiki page %q already exists with content you have not seen; use wiki_read, then write a version that keeps what still holds, or change a part with wiki_edit", slug)
	}
	ec.Observer.Record(wikiKey(slug), time.Time{}, blobs.Hash([]byte(current)))
	return fmt.Errorf("wiki page %q already exists with content you have not seen. Nothing was written. Its text follows; write again with a version that keeps what still holds, or change a part with wiki_edit.\n\n%s", slug, current)
}

// listWiki names all personal and shared pages, or those that match a query, with an excerpt of each.
func (r *Registry) listWiki(ctx context.Context, query string) (string, error) {
	pages, err := r.wiki.List()
	if err != nil {
		return "", err
	}
	var lines []string
	for _, slug := range pages {
		if query == "" {
			lines = append(lines, slug)
			continue
		}
		body, err := r.wiki.Read(slug)
		if err != nil {
			continue
		}
		if excerpt, ok := matchPage(slug, body, query); ok {
			lines = append(lines, slug+": "+excerpt)
		}
	}
	shared, err := r.Team.Pages(ctx, query)
	for _, p := range shared {
		if query == "" {
			lines = append(lines, p.Ref())
		} else {
			lines = append(lines, p.Ref()+": "+strings.Join(strings.Fields(p.Snippet), " "))
		}
	}
	if err != nil { // the personal pages are still worth showing
		lines = append(lines, "(shared pages are unavailable: "+err.Error()+")")
	}
	if len(lines) == 0 && query != "" {
		return "(no wiki page matches)", nil
	}
	if len(lines) == 0 {
		return "(no wiki pages)", nil
	}
	return strings.Join(lines, "\n"), nil
}

// searchWiki searches personal and shared wiki pages for query words, returning matching lines with up to limit results.
func (r *Registry) searchWiki(ctx context.Context, query string, limit int) (string, error) {
	if query == "" {
		return "", errors.New("query is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	pages, err := r.wiki.List()
	if err != nil {
		return "", err
	}
	words := strings.Fields(strings.ToLower(query))
	var results []string
	for _, slug := range pages {
		if len(results) >= limit {
			break
		}
		body, err := r.wiki.Read(slug)
		if err != nil {
			continue
		}
		if matches := matchingLines(slug, body, words); len(matches) > 0 {
			results = append(results, slug+":\n  "+strings.Join(matches, "\n  "))
		}
	}
	var sharedErr error
	if len(results) < limit {
		shared, err := r.Team.Pages(ctx, query)
		sharedErr = err
		for _, p := range shared {
			if len(results) >= limit {
				break
			}
			snippet := strings.Join(strings.Fields(p.Snippet), " ")
			if snippet != "" {
				results = append(results, p.Ref()+":\n  "+store.Truncate(snippet, 300))
			} else {
				results = append(results, p.Ref())
			}
		}
	}
	if sharedErr != nil {
		results = append(results, "(shared pages are unavailable: "+sharedErr.Error()+")")
	}
	if len(results) == 0 {
		return "(no wiki page matches)", nil
	}
	return strings.Join(results, "\n"), nil
}

func matchingLines(slug, body string, words []string) []string {
	text := strings.ToLower(slug + "\n" + body)
	for _, w := range words {
		if !strings.Contains(text, w) {
			return nil
		}
	}
	var lines []string
	lineNum := 0
	for line := range strings.Lines(body) {
		lineNum++
		lower := strings.ToLower(line)
		for _, w := range words {
			if strings.Contains(lower, w) {
				lines = append(lines, fmt.Sprintf("L%d: %s", lineNum, store.Truncate(strings.TrimSpace(line), 200)))
				break
			}
		}
		if len(lines) >= 3 {
			break
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "(matched page name)")
	}
	return lines
}

// matchPage reports whether a page contains every word of the query, and returns the first line with one of them.
func matchPage(slug, body, query string) (string, bool) {
	words := strings.Fields(strings.ToLower(query))
	text := strings.ToLower(slug + "\n" + body)
	for _, w := range words {
		if !strings.Contains(text, w) {
			return "", false
		}
	}
	for line := range strings.Lines(body) {
		for _, w := range words {
			if strings.Contains(strings.ToLower(line), w) {
				return store.Truncate(strings.TrimSpace(line), 200), true
			}
		}
	}
	return "", true
}

// explainMissingPage names the pages that do exist, so the model does not guess again.
func (r *Registry) explainMissingPage(slug string, err error) error {
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	pages, _ := r.wiki.List()
	if len(pages) == 0 {
		return fmt.Errorf("there is no wiki page %q; the wiki is empty", slug)
	}
	return fmt.Errorf("there is no wiki page %q; existing pages: %s", slug, strings.Join(pages, ", "))
}
