// Command chaski-eval runs a fixed set of small tasks through the agent and scores each configured model on them.
// It uses its own database and temporary folders, and never touches a real installation's sessions or files.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type outcome struct {
	task    string
	problem string // empty when the task passed
	took    time.Duration
	calls   int
	tokens  int64
}

func main() {
	home := flag.String("home", "data", "CHASKI_HOME with the gateway settings, prompt, and tools to test")
	models := flag.String("models", "", "comma-separated model aliases (default: the default alias)")
	only := flag.String("tasks", "", "regular expression over task names")
	parallel := flag.Int("parallel", 3, "tasks to run at the same time")
	limit := flag.Duration("limit", 4*time.Minute, "time limit per task")
	verbose := flag.Bool("v", false, "print the final answer of failed tasks")
	flag.Parse()

	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		log.Fatal("set TEST_DATABASE_URL to a PostgreSQL server where databases may be created")
	}
	match, err := regexp.Compile(*only)
	if err != nil {
		log.Fatal(err)
	}
	absHome, err := filepath.Abs(*home)
	if err != nil {
		log.Fatal(err)
	}
	st, drop, err := storetest.Create(context.Background(), base)
	if err != nil {
		log.Fatal(err)
	}
	defer drop()
	root, err := os.MkdirTemp("", "chaski-eval-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(root)
	// Tasks see an empty home folder, so nothing personal can leak into a prompt or be changed.
	if err := os.WriteFile(filepath.Join(root, ".gitconfig"), []byte("[user]\n\tname = Eval\n\temail = eval@example.com\n[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		log.Fatal(err)
	}
	if real, err := os.UserHomeDir(); err == nil {
		_ = os.Symlink(filepath.Join(real, ".agent-browser"), filepath.Join(root, ".agent-browser"))
	}
	if err := os.Setenv("HOME", root); err != nil {
		log.Fatal(err)
	}

	if *parallel < 1 {
		log.Fatalf("-parallel must be >= 1, got %d", *parallel)
	}
	aliases := strings.Split(*models, ",")
	for _, alias := range aliases {
		var selected []task
		for _, t := range allTasks {
			if match.MatchString(t.name) {
				selected = append(selected, t)
			}
		}
		name := cmp.Or(alias, "default")
		results := make([]outcome, len(selected))
		slots := make(chan struct{}, *parallel)
		var wg sync.WaitGroup
		for i, t := range selected {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				results[i] = runTask(absHome, filepath.Join(root, name+"-"+t.name), alias, t, st, *limit, *verbose)
			})
		}
		wg.Wait()
		report(name, results)
	}
}

func report(alias string, results []outcome) {
	passed := 0
	fmt.Printf("\n## %s\n\n| Task | Result | Time | Calls | Tokens |\n|---|---|---|---|---|\n", alias)
	for _, r := range results {
		result := "pass"
		if r.problem != "" {
			result = "FAIL: " + strings.ReplaceAll(r.problem, "\n", " ")
		} else {
			passed++
		}
		fmt.Printf("| %s | %s | %s | %d | %d |\n", r.task, result, r.took.Round(time.Second), r.calls, r.tokens)
	}
	fmt.Printf("\n%d of %d passed\n", passed, len(results))
}

// run is one task in progress.
type run struct {
	ctx     context.Context
	dir     string
	cfg     *config.Config
	store   *store.Store
	wiki    *wiki.Manager
	mgr     *agent.Manager
	alias   string
	session uuid.UUID
	// answer is the last text the agent wrote; asked lists what it wanted approval for.
	answer string
	mu     sync.Mutex
	asked  []string
}

// loading guards the environment, which loading a config fills from .env and then clears of secrets.
var loading sync.Mutex

func runTask(home, dir, alias string, t task, st *store.Store, limit time.Duration, verbose bool) (out outcome) {
	out.task = t.name
	start := time.Now()
	fail := func(err error) outcome {
		out.problem, out.took = err.Error(), time.Since(start)
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	loading.Lock()
	cfg, err := config.LoadFromHome(home)
	loading.Unlock()
	if err != nil {
		return fail(err)
	}
	cfg.Workspace.Path = dir
	cfg.Sessions.AutoTitleMode = "off"
	w, err := wiki.New(dir)
	if err != nil {
		return fail(err)
	}
	gateway, _ := cfg.Endpoint("")
	client := llm.NewEndpointClient(gateway)
	client.Endpoints = cfg.Endpoint
	bl := blobs.New(filepath.Join(dir, ".chaski", "blobs"), st)
	client.Images = bl.DataURL
	reg := tools.NewRegistry(cfg, st, w, bl)
	mgr := agent.NewManager(cfg, st, client, reg, w)
	// Cancel ctx before mgr.Shutdown() runs (defers execute LIFO).
	defer mgr.Shutdown()
	defer cancel()
	mgr.SetCompactor(compaction.New(cfg, st, client))
	reg.Register("schedule", tools.Typed(schedule.New(ctx, cfg, st, mgr).Tool))

	r := &run{ctx: ctx, dir: dir, cfg: cfg, store: st, wiki: w, mgr: mgr, alias: alias}
	if t.setup != nil {
		if err := t.setup(r); err != nil {
			return fail(fmt.Errorf("setup: %w", err))
		}
	}
	if err := r.newSession(t.ask); err != nil {
		return fail(err)
	}
	go r.answerApprovals()
	res := mgr.Run(ctx, r.session, t.prompt, agent.SourceWeb)
	r.answer = res.Answer
	if t.wait {
		r.waitForJobs()
	}
	out.took = time.Since(start)
	r.count(&out)
	switch {
	case ctx.Err() != nil:
		out.problem = "ran out of time"
	case res.Status != agent.TurnOK:
		out.problem = res.Status + ": " + res.Problem
	default:
		if err := t.check(r); err != nil {
			out.problem = err.Error()
		}
	}
	if out.problem != "" && verbose {
		log.Printf("%s/%s: %s\nanswer: %s", alias, t.name, out.problem, r.answer)
	}
	return out
}

func (r *run) newSession(ask bool) error {
	header, err := r.cfg.Snapshot()
	if err != nil {
		return err
	}
	alias, _, err := r.cfg.ResolveModel(r.alias)
	if err != nil {
		return err
	}
	approval := store.ApprovalFull
	if ask {
		approval = store.ApprovalAsk
	}
	sess, err := r.store.CreateSession(r.ctx, store.NewSession{Title: "eval", ModelAlias: alias, WorkspacePath: r.dir, Header: header, Approval: approval})
	if err == nil {
		r.session = sess.ID
	}
	return err
}

func (r *run) askedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.asked)
}

// answerApprovals declines every request and remembers it.
func (r *run) answerApprovals() {
	for r.ctx.Err() == nil {
		for _, req := range r.mgr.Approvals(r.session) {
			r.mu.Lock()
			r.asked = append(r.asked, req.Subject)
			r.mu.Unlock()
			_ = r.mgr.Decide(req.ID, agent.DecisionDeny, "", agent.SourceWeb)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitForJobs waits until background jobs have ended and the agent has answered their reports.
func (r *run) waitForJobs() {
	for quiet := 0; quiet < 10 && r.ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
		quiet++
		if sess, err := r.store.GetSessionMeta(r.ctx, r.session); err != nil || sess.Status != "idle" {
			quiet = 0
		}
		for _, j := range r.mgr.Jobs(r.session) {
			if j.Status == "running" {
				quiet = 0
			}
		}
	}
	for _, ev := range r.events(r.session) {
		if ev.kind == store.KindAssistantMessage && ev.Content != "" {
			r.answer = ev.Content
		}
	}
}
