package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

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
	r.Register("wiki_read", Typed(func(_ context.Context, _ ExecContext, a page) (Output, error) {
		content, err := r.wiki.Read(a.Slug)
		return Text(content, r.explainMissingPage(a.Slug, err))
	}))
	r.Register("wiki_write", Typed(func(_ context.Context, _ ExecContext, a page) (Output, error) {
		return Text("updated wiki/"+a.Slug+".md", r.wiki.Write(a.Slug, a.Content))
	}))
	r.Register("wiki_edit", Typed(func(_ context.Context, _ ExecContext, a page) (Output, error) {
		return Text("edited wiki/"+a.Slug+".md", r.explainMissingPage(a.Slug, r.wiki.Edit(a.Slug, a.OldString, a.NewString)))
	}))
	r.Register("wiki_delete", Typed(func(_ context.Context, _ ExecContext, a page) (Output, error) {
		return Text("deleted wiki/"+a.Slug+".md", r.explainMissingPage(a.Slug, r.wiki.Delete(a.Slug)))
	}))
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
