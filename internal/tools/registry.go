package tools

import (
	"chaski/internal/device"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/sites"
	"chaski/internal/store"
	"chaski/internal/team"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

// Output is what a tool returns. Images are shown to the model; Change records a file the call wrote.
// Shown is the path of a file to open beside the chat.
type Output struct {
	Text   string
	Images []store.Attachment
	Change *FileChange
	Shown  string
}

// Handler runs one built-in tool.
type Handler func(ctx context.Context, ec ExecContext, args json.RawMessage) (Output, error)

// Typed adapts a function with decoded arguments to a Handler.
func Typed[A any](fn func(context.Context, ExecContext, A) (Output, error)) Handler {
	return func(ctx context.Context, ec ExecContext, raw json.RawMessage) (Output, error) {
		var a A
		if err := json.Unmarshal(raw, &a); err != nil {
			return Output{}, fmt.Errorf("invalid arguments: %w", err)
		}
		return fn(ctx, ec, a)
	}
}

// Text wraps the usual (string, error) result of a tool without images or file changes.
func Text(s string, err error) (Output, error) {
	return Output{Text: s}, err
}

type ExecContext struct {
	SessionID uuid.UUID
	// RootID is the visible parent session for a subagent. Device grants use it,
	// just as approval grants do; SessionID still identifies the child's jobs.
	RootID    uuid.UUID
	CallID       string
	Workspace    string
	LocalFolders []store.LocalFolder
	Observer     *FileObserver
	OnOutput     func(string)
}

func (ec ExecContext) deviceSession() string {
	if ec.RootID != uuid.Nil {
		return ec.RootID.String()
	}
	return ec.SessionID.String()
}

// Result is an Output after redaction and the size cap.
type Result struct {
	SpillResult
	Images []store.Attachment
	Change *FileChange
	Shown  string
	Panel  *PanelCall
}

// PanelCall is a call that opens its plugin's page beside the chat. The page gets the arguments.
type PanelCall struct {
	Plugin string          `json:"plugin"`
	Args   json.RawMessage `json:"args"`
}

type Registry struct {
	files     pathLocks
	cfg       *config.Config
	store     *store.Store
	wiki      *wiki.Manager
	blobs     *blobs.Store
	spills    *SpillManager
	Jobs      *JobManager
	Computers device.Hub

	browsers sync.Map // session IDs with an open browser
	// Team holds the wiki pages shared with others. Nil outside Chaski Enterprise.
	Team      *team.Client
	seenPages sync.Map // seenPage -> version of the shared page the session last read or wrote
	builtins  map[string]Handler
	// MCP runs tools whose handler is "mcp".
	MCP func(ctx context.Context, name string, args json.RawMessage) (Output, error)
	// ResolveMCP turns a call to an MCP server's gateway into the call it stands for.
	ResolveMCP func(spec config.ToolSpec, args json.RawMessage) (config.ToolSpec, json.RawMessage, error)
	// CloseMCP ends the MCP servers. Close calls it.
	CloseMCP func()
	// PluginEnv returns the KEY=VALUE entries for a plugin's tool calls, or an error when the plugin is off.
	PluginEnv func(pluginID string) ([]string, error)
	// Opens returns the extensions of the files that plugins show beside a chat.
	Opens func() []string
	// Sites keeps the versions of sites.
	Sites *sites.Versions
	// OnSitesChanged is invoked when the agent registers, updates, or deletes a site.
	OnSitesChanged func()
}

func NewRegistry(cfg *config.Config, st *store.Store, w *wiki.Manager, bl *blobs.Store) *Registry {
	r := &Registry{
		cfg:      cfg,
		store:    st,
		wiki:     w,
		blobs:    bl,
		spills:   NewSpillManager(cfg.Workspace.Path, st),
		Jobs:     NewJobManager(),
		builtins: make(map[string]Handler),
		Sites:    sites.New(filepath.Join(cfg.Workspace.Path, ".chaski", "sites"), st),
	}
	r.registerFileTools()
	r.registerWikiTools()
	r.registerSiteTools()
	r.Register("execute", Typed(r.runExecute))
	r.Register("browser", Typed(r.runBrowser))
	r.Register(config.SettingsTool, r.runSettings)
	r.Register("todo_write", Typed(runTodoWrite))
	r.Register("session_search", Typed(r.runSessionSearch))
	r.Register("session_read", Typed(r.runSessionRead))
	r.Register("web_search", Typed(func(ctx context.Context, _ ExecContext, a struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}) (Output, error) {
		return Text(runWebSearch(ctx, cfg.Settings().SearXNGURL, a.Query, a.Limit))
	}))
	r.Register("web_read", Typed(func(ctx context.Context, _ ExecContext, a struct {
		URL string `json:"url"`
	}) (Output, error) {
		return Text(runWebRead(ctx, cfg.Settings().FirecrawlURL, cfg.Search.FirecrawlAPIKey, a.URL))
	}))
	return r
}

// Look returns how an image looks, to compare it with others.
func (r *Registry) Look(img store.Attachment) (blobs.Look, error) { return r.blobs.Look(img) }

// Register adds a built-in tool. Packages that need the registry's callers, such as subagents, register their own.
func (r *Registry) Register(name string, h Handler) {
	r.builtins[name] = h
}

// Close stops background jobs, browsers and MCP servers, all at once because a shutdown has little time.
func (r *Registry) Close() {
	var wg sync.WaitGroup
	wg.Go(r.Jobs.KillAll)
	wg.Go(r.closeBrowsers)
	wg.Go(r.Computers.Close)
	if r.CloseMCP != nil {
		wg.Go(r.CloseMCP)
	}
	wg.Wait()
}

// Resolve returns the tool a call really runs and its arguments. Approve and execute that, not what the model named.
func (r *Registry) Resolve(specs []config.ToolSpec, name string, args json.RawMessage) (config.ToolSpec, json.RawMessage, error) {
	if resolved, unwrapped, handled, err := r.resolveGateway(specs, name, args); handled {
		return resolved, unwrapped, err
	}
	i := slices.IndexFunc(specs, func(s config.ToolSpec) bool { return s.Name == name })
	if i < 0 {
		return config.ToolSpec{}, nil, fmt.Errorf("tool %q is not enabled in this session", name)
	}
	if specs[i].Handler == "mcp" && r.ResolveMCP != nil {
		return r.ResolveMCP(specs[i], args)
	}
	return specs[i], args, nil
}

// Execute dispatches a resolved tool call and applies the output cap.
func (r *Registry) Execute(ctx context.Context, ec ExecContext, spec config.ToolSpec, args json.RawMessage) (Result, error) {
	var out Output
	var err error
	var env []string
	if spec.PluginID != "" && r.PluginEnv != nil {
		if env, err = r.PluginEnv(spec.PluginID); err != nil {
			return Result{}, err
		}
	}
	switch spec.Handler {
	case "builtin":
		h, ok := r.builtins[spec.Name]
		if !ok {
			return Result{}, fmt.Errorf("unknown builtin tool %q", spec.Name)
		}
		out, err = h(ctx, ec, args)
	case "exec":
		out, err = r.runExec(ctx, ec, spec, args, env)
	case "http":
		out, err = Text(RunHTTPTool(ctx, spec, args, env))
	case "mcp":
		if r.MCP == nil {
			return Result{}, fmt.Errorf("MCP servers are not running")
		}
		out, err = r.MCP(ctx, spec.Name, args)
	default:
		return Result{}, fmt.Errorf("unsupported tool handler %q", spec.Handler)
	}
	if out.Change != nil {
		out.Change.Diff = r.cfg.Redact(out.Change.Diff)
	}
	var panel *PanelCall
	if spec.Panel && spec.PluginID != "" && err == nil {
		panel = &PanelCall{Plugin: spec.PluginID, Args: args}
	}
	// Output produced before a failure is still returned: a failed command's log is what explains it.
	return Result{SpillResult: r.spills.CapFor(ctx, ec.Workspace, r.cfg.Redact(out.Text)), Images: out.Images, Change: out.Change, Shown: out.Shown, Panel: panel}, err
}
