package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type HookFunc func(ctx context.Context, sessionID uuid.UUID, args json.RawMessage) (string, error)

type ExecContext struct {
	SessionID uuid.UUID
	Workspace string
	Observer  *FileObserver
	OnOutput  func(string)
}

type Registry struct {
	cfg      *config.Config
	store    *store.Store
	wiki     *wiki.Manager
	spills   *SpillManager
	jobs     *JobManager
	Subagent HookFunc
	PiAgent  HookFunc
}

func NewRegistry(cfg *config.Config, st *store.Store, w *wiki.Manager) *Registry {
	return &Registry{
		cfg:    cfg,
		store:  st,
		wiki:   w,
		spills: NewSpillManager(cfg.Workspace.Path, st),
		jobs:   NewJobManager(),
	}
}

// Execute dispatches a tool call against the session's frozen tool specs and applies byte-cap/spill.
func (r *Registry) Execute(ctx context.Context, ec ExecContext, specs []config.ToolSpec, name string, argsJSON json.RawMessage) (SpillResult, error) {
	var spec *config.ToolSpec
	for i := range specs {
		if specs[i].Name == name {
			spec = &specs[i]
			break
		}
	}
	if spec == nil {
		return SpillResult{}, fmt.Errorf("tool %q is not enabled in this session", name)
	}

	var rawOut string
	var err error
	switch spec.Handler {
	case "builtin":
		rawOut, err = r.runBuiltin(ctx, ec, name, argsJSON)
	case "exec":
		rawOut, err = RunExecTool(ctx, ec.Workspace, r.cfg.Workspace.ConfigDir, *spec, argsJSON)
	case "http":
		rawOut, err = RunHTTPTool(ctx, *spec, argsJSON)
	default:
		return SpillResult{}, fmt.Errorf("unsupported tool handler %q", spec.Handler)
	}
	if err != nil {
		return SpillResult{}, err
	}
	return r.spills.Cap(ctx, rawOut), nil
}

func (r *Registry) runBuiltin(ctx context.Context, ec ExecContext, name string, argsJSON json.RawMessage) (string, error) {
	switch name {
	case "read":
		var a struct {
			Path   string `json:"path"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runRead(ec.Workspace, ec.Observer, a.Path, a.Offset, a.Limit)

	case "write":
		var a struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runWrite(ec.Workspace, ec.Observer, a.Path, a.Content)

	case "edit":
		var a struct {
			Path       string `json:"path"`
			OldString  string `json:"old_string"`
			NewString  string `json:"new_string"`
			ReplaceAll bool   `json:"replace_all"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runEdit(ec.Workspace, ec.Observer, a.Path, a.OldString, a.NewString, a.ReplaceAll)

	case "glob":
		var a struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runGlob(ec.Workspace, a.Pattern, a.Path)

	case "grep":
		var a struct {
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
			Glob    string `json:"glob"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runGrep(ctx, ec.Workspace, a.Pattern, a.Path, a.Glob)

	case "execute":
		var a struct {
			Command         string `json:"command"`
			Cwd             string `json:"cwd"`
			TimeoutSec      int    `json:"timeout_sec"`
			RunInBackground bool   `json:"run_in_background"`
			JobID           string `json:"job_id"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		if a.JobID != "" {
			return r.jobs.Poll(a.JobID)
		}
		if a.RunInBackground {
			return r.jobs.Start(ec.Workspace, a.Cwd, a.Command)
		}
		return RunBash(ctx, ec.Workspace, a.Cwd, a.Command, a.TimeoutSec, ec.OnOutput)

	case "web_search":
		var a struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runWebSearch(ctx, r.cfg.Search.SearXNGURL, a.Query, a.Limit)

	case "web_read":
		var a struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return runWebRead(ctx, r.cfg.Search.FirecrawlURL, r.cfg.Search.FirecrawlAPIKey, a.URL)

	case "wiki_list":
		pages, err := r.wiki.List()
		if err != nil {
			return "", err
		}
		if len(pages) == 0 {
			return "(no wiki pages)", nil
		}
		return strings.Join(pages, "\n"), nil

	case "wiki_read":
		var a struct{ Slug string `json:"slug"` }
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		return r.wiki.Read(a.Slug)

	case "wiki_write":
		var a struct {
			Slug    string `json:"slug"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		if err := r.wiki.Write(a.Slug, a.Content); err != nil {
			return "", err
		}
		return "updated wiki/" + a.Slug + ".md", nil

	case "wiki_edit":
		var a struct {
			Slug      string `json:"slug"`
			OldString string `json:"old_string"`
			NewString string `json:"new_string"`
		}
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		if err := r.wiki.Edit(a.Slug, a.OldString, a.NewString); err != nil {
			return "", err
		}
		return "edited wiki/" + a.Slug + ".md", nil

	case "wiki_delete":
		var a struct{ Slug string `json:"slug"` }
		if err := json.Unmarshal(argsJSON, &a); err != nil {
			return "", err
		}
		if err := r.wiki.Delete(a.Slug); err != nil {
			return "", err
		}
		return "deleted wiki/" + a.Slug + ".md", nil

	case "session_search":
		return r.runSessionSearch(ctx, argsJSON)

	case "session_read":
		return r.runSessionRead(ctx, argsJSON)

	case "subagent":
		if r.Subagent == nil {
			return "", fmt.Errorf("subagent hook not configured")
		}
		return r.Subagent(ctx, ec.SessionID, argsJSON)

	case "pi_agent":
		if r.PiAgent == nil {
			return "", fmt.Errorf("pi_agent hook not configured")
		}
		return r.PiAgent(ctx, ec.SessionID, argsJSON)

	default:
		return "", fmt.Errorf("unknown builtin tool %q", name)
	}
}

func (r *Registry) runSessionSearch(ctx context.Context, argsJSON json.RawMessage) (string, error) {
	var a struct {
		Query     string `json:"query"`
		SessionID string `json:"session_id"`
		Since     string `json:"since"`
		Limit     int    `json:"limit"`
	}
	if err := json.Unmarshal(argsJSON, &a); err != nil {
		return "", err
	}
	var opts store.SearchOptions
	opts.Limit = a.Limit
	if a.SessionID != "" {
		id, err := uuid.Parse(a.SessionID)
		if err != nil {
			return "", err
		}
		opts.SessionID = &id
	}
	if a.Since != "" {
		t, err := time.Parse(time.RFC3339, a.Since)
		if err != nil {
			return "", err
		}
		opts.Since = &t
	}
	hits, err := r.store.SearchSessions(ctx, a.Query, opts)
	if err != nil {
		return "", err
	}
	out, _ := json.MarshalIndent(hits, "", "  ")
	return string(out), nil
}

func (r *Registry) runSessionRead(ctx context.Context, argsJSON json.RawMessage) (string, error) {
	var a struct {
		SessionID string `json:"session_id"`
		StartSeq  int64  `json:"start_seq"`
		EndSeq    int64  `json:"end_seq"`
	}
	if err := json.Unmarshal(argsJSON, &a); err != nil {
		return "", err
	}
	id, err := uuid.Parse(a.SessionID)
	if err != nil {
		return "", err
	}
	events, err := r.store.ReadEventsRange(ctx, id, a.StartSeq, a.EndSeq)
	if err != nil {
		return "", err
	}
	out, _ := json.MarshalIndent(events, "", "  ")
	return string(out), nil
}
