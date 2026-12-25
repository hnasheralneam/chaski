package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"chaski/internal/blobs"
)

const maxShownPage = 8 << 10

func (r *Registry) registerWikiTools() {
	type page struct {
		Slug      string `json:"slug"`
		Content   string `json:"content"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	r.Register("wiki_list", Typed(func(context.Context, ExecContext, struct{}) (Output, error) {
		pages, err := r.wiki.List()
		if err == nil && len(pages) == 0 {
			return Output{Text: "(no wiki pages)"}, nil
		}
		return Text(strings.Join(pages, "\n"), err)
	}))
	r.Register("wiki_read", Typed(func(_ context.Context, ec ExecContext, a page) (Output, error) {
		content, err := r.wiki.Read(a.Slug)
		if err == nil {
			ec.Observer.Record(wikiKey(a.Slug), time.Time{}, blobs.Hash([]byte(content)))
		}
		return Text(content, r.explainMissingPage(a.Slug, err))
	}))
	r.Register("wiki_write", Typed(func(_ context.Context, ec ExecContext, a page) (Output, error) {
		return Text("updated wiki/"+a.Slug+".md", r.wiki.Update(a.Slug, func(current string, exists bool) (string, error) {
			if exists && current != a.Content && !sawPage(ec, a.Slug, current) {
				return "", unseenPage(ec, a.Slug, current)
			}
			ec.Observer.Record(wikiKey(a.Slug), time.Time{}, blobs.Hash([]byte(a.Content)))
			return a.Content, nil
		}))
	}))
	r.Register("wiki_edit", Typed(func(_ context.Context, ec ExecContext, a page) (Output, error) {
		return Text("edited wiki/"+a.Slug+".md", r.explainMissingPage(a.Slug, r.wiki.Update(a.Slug, func(current string, exists bool) (string, error) {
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
				ec.Observer.Record(wikiKey(a.Slug), time.Time{}, blobs.Hash([]byte(updated)))
			}
			return updated, nil
		})))
	}))
	r.Register("wiki_delete", Typed(func(_ context.Context, _ ExecContext, a page) (Output, error) {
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
