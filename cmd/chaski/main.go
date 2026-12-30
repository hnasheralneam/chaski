package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"chaski/internal/agent"
	"chaski/internal/api"
	"chaski/internal/backup"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/defaults"
	"chaski/internal/discord"
	"chaski/internal/llm"
	"chaski/internal/logs"
	"chaski/internal/mcp"
	"chaski/internal/memory"
	"chaski/internal/notify"
	"chaski/internal/peer"
	"chaski/internal/plugins"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/team"
	"chaski/internal/tools"
	"chaski/internal/updates"
	"chaski/internal/wiki"
	"chaski/web"

	"github.com/google/uuid"
)

// version is set by release builds.
var version = "dev"

// checkPi makes sure the coding agent is installed. Finding the binary is immediate; running --version happens in the
// background so Node.js startup does not delay the HTTP server.
func checkPi(ctx context.Context, binary string) error {
	if _, err := exec.LookPath(binary); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("it is not installed. Get it from https://github.com/earendil-works/pi/releases, or with Node.js 22.19 or newer: npm install -g @earendil-works/pi-coding-agent@1")
		}
		return fmt.Errorf("locate %s: %w", binary, err)
	}
	go func() {
		vctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(vctx, binary, "--version").CombinedOutput()
		if err != nil && ctx.Err() == nil {
			log.Printf("pi coding agent check (%s --version): %v: %s", binary, err, store.Truncate(strings.TrimSpace(string(out)), 500))
		}
	}()
	return nil
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "plugin":
			os.Exit(runPluginCmd(os.Args[2:]))
		case "export", "import":
			os.Exit(runBackupCmd(os.Args[1], os.Args[2:]))
		}
	}
	environ := os.Environ() // as it was before .env, for a restart
	home := flag.String("home", "", "path to CHASKI_HOME directory holding config and agent data (default: $CHASKI_HOME or ./data)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	patch := flag.Bool("latest-patch", false, "print the newest available patch tag for this build")
	flag.Parse()
	if *patch {
		tag, err := updates.LatestPatch(version)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(tag)
		return
	}
	if *showVersion {
		fmt.Println("chaski", version)
		return
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50) // a little more CPU while busy, for a third less memory
	}

	homeDir, err := config.ResolveHome(*home)
	if err != nil {
		log.Fatalf("find home: %v", err)
	}
	if err := backup.Recover(homeDir); err != nil {
		log.Fatalf("undo the import that was cut off: %v", err)
	}
	created, err := defaults.Install(homeDir)
	if err != nil {
		log.Fatalf("write default files: %v", err)
	}
	if created {
		log.Printf("created %s with the default settings", homeDir)
	}
	cfg, err := config.LoadFromHome(homeDir)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	// Open the log as early as the config allows, so startup failures land in it too.
	serverLog, err := logs.Open(filepath.Join(cfg.Workspace.ConfigDir, "logs"), cfg.Redact)
	log.SetOutput(serverLog)
	if err != nil {
		log.Printf("server log: %v", err)
	}
	logs.Info("chaski %s starting (home=%s)", version, homeDir)
	if cfg.Database.DSN == "" {
		log.Fatalf("Chaski still needs the database address (DATABASE_URL). Fill in %s and start it again.", filepath.Join(homeDir, ".env"))
	}
	ctx, shutdown := context.WithCancel(context.Background())
	defer shutdown()
	stop := &stopper{}
	stop.watch(ctx, shutdown)

	if err := checkPi(ctx, cfg.Pi.Binary); err != nil {
		log.Fatalf("Chaski needs the Pi coding agent, but %v", err)
	}

	for _, name := range []string{".env", "mcp.json", "endpoints.json", "credentials.json"} {
		p := filepath.Join(cfg.Workspace.ConfigDir, name)
		if mode, warn := config.CheckFilePermissions(p); warn {
			logs.Info("WARNING: %s is readable by others (mode %04o); run chmod 600 %s", p, mode, p)
		}
	}

	// Taken before anything else: a second copy must stop here, not settle the sessions the first one is running.
	listener, err := net.Listen("tcp", cfg.Server.ListenAddr)
	if err != nil {
		log.Fatalf("http server: %v", err)
	}
	st, err := store.New(ctx, cfg.Database.DSN)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	if backup.Pending(homeDir) {
		logs.Info("importing a backup; this can take a few minutes")
		if err := backup.ImportPending(ctx, cfg, st, homeDir, version); err != nil {
			log.Printf("import backup: %v", err)
		}
		st.Close()
		if ctx.Err() != nil {
			return // asked to stop; what was not imported yet is tried again at the next start
		}
		restart(environ) // the settings may be other ones now
	}

	w, err := wiki.New(cfg.Workspace.Path)
	if err != nil {
		log.Fatalf("init wiki: %v", err)
	}

	gateway, _ := cfg.Endpoint("") // always there, if perhaps without an address
	llmClient := llm.NewEndpointClient(gateway)
	if saved, ok, err := store.LoadState[map[string][]string](ctx, st, "effort_levels"); err == nil && ok {
		llmClient.ImportEfforts(saved)
	}
	llmClient.OnEffortsChanged = func(all map[string][]string) {
		if err := store.SaveState(ctx, st, "effort_levels", all); err != nil {
			log.Printf("save effort levels: %v", err)
		}
	}
	if saved, ok, err := store.LoadState[map[string]map[string]int](ctx, st, "context_limits"); err == nil && ok {
		for ep, limits := range saved {
			cfg.SetContextLimits(ep, limits)
		}
	}
	bl := blobs.New(filepath.Join(cfg.Workspace.Path, ".chaski", "blobs"), st)
	bl.DeleteUnused(w)
	llmClient.Images, llmClient.Endpoints = bl.DataURL, cfg.Endpoint
	watchContextLimits(ctx, cfg, st)
	reg := tools.NewRegistry(cfg, st, w, bl)
	mgr := agent.NewManager(cfg, st, llmClient, reg, w)
	shared := team.New(cfg)
	reg.Team, cfg.TeamContext = shared, shared.ContextLine
	mgr.SetCompactor(compaction.New(cfg, st, llmClient))
	go reg.Sites.SaveFirst(ctx)
	reg.OnSitesChanged = func() { mgr.Broadcast(agent.StreamEvent{Type: "sites_updated"}) }

	mcpServers := mcp.New(ctx, filepath.Join(cfg.Workspace.ConfigDir, "mcp.json"), cfg.Workspace.Path, bl)
	reg.CloseMCP = mcpServers.Close
	pluginMgr, err := plugins.New(cfg.Workspace.ConfigDir)
	if err != nil {
		log.Printf("plugins: %v", err)
	}
	pluginMgr.NoNetwork = cfg.Server.Managed // pages get no way around the relay
	pluginMgr.APIURL = localAPIURL(cfg.Server.ListenAddr)
	pluginMgr.MCPState = mcpServers.PluginState
	pluginsUpdated := func() { mgr.Broadcast(agent.StreamEvent{Type: "plugins_updated"}) }
	mcpServers.PluginServers, mcpServers.OnPluginState = pluginMgr.MCPServers, pluginsUpdated
	reg.MCP, reg.ResolveMCP, reg.PluginEnv = mcpServers.Call, mcpServers.Resolve, pluginMgr.EnvFor
	reg.Opens = pluginMgr.Opens
	cfg.ExtraTools = func() []config.ToolSpec {
		return append(pluginMgr.Tools(), mcpServers.Tools()...)
	}
	cfg.PluginApprovals = pluginMgr.Approvals
	cfg.ExtraSecrets = func() []string {
		return append(pluginMgr.Secrets(), mcpServers.Secrets()...)
	}
	cfg.PluginContext = pluginMgr.ContextLine
	cfg.PluginInfo = pluginMgr.Info
	if err := mcpServers.Start(); err != nil {
		log.Fatalf("mcp servers: %v", err)
	}
	pluginMgr.OnChange = func() {
		mcpServers.SyncPlugins()
		pluginsUpdated()
	}
	mcpServers.SyncPlugins() // after Start, so that the servers of mcp.json have their names first
	push, err := notify.New(ctx, st)
	if err != nil {
		log.Fatalf("init notifications: %v", err)
	}
	mgr.Notify = push.Send
	schedules := schedule.New(ctx, cfg, st, mgr)
	reg.Register("schedule", tools.Typed(schedules.Tool))
	if err := mgr.Recover(ctx); err != nil {
		log.Fatalf("recover sessions: %v", err)
	}
	mgr.ResumeRestarted(ctx)
	if err := schedules.Start(); err != nil {
		log.Fatalf("start schedules: %v", err)
	}
	memory.New(cfg, st, llmClient, w).Start(ctx)
	peerMgr, err := peer.NewManager(ctx, cfg, st, llmClient, w, mgr.Broadcast, push.Send)
	if err != nil {
		log.Fatalf("init peer manager: %v", err)
	}
	peerMgr.Sites = reg.Sites
	if err := peerMgr.Start(); err != nil {
		log.Printf("start peer manager: %v", err)
	}
	chatFailed := false
	shared.Start(ctx, func(info team.Info) {
		servers := map[string]mcp.Server{}
		for _, name := range info.MCPServers {
			address, headers := shared.MCPServer(name)
			servers["team-"+name] = mcp.Server{URL: address, Headers: headers}
		}
		mcpServers.SetManaged(servers)
		go pluginMgr.Preinstall(ctx, info.Plugins) // a slow download must not hold up the chat
		if info.ChatURL == "" {
			return
		}
		err := peerMgr.JoinManaged(ctx, info.ChatURL, cmp.Or(info.DisplayName, info.Username), shared.ChatInvite)
		if err != nil && !chatFailed {
			log.Printf("join the organization's chat server: %v", err)
		}
		chatFailed = err != nil
	})
	pluginMgr.StartAutoUpdate(ctx)
	for name, reason := range cfg.UnavailableTools() {
		logs.Info("tool %s is off: %s", name, reason)
	}

	discordMgr := discord.NewManager(ctx, cfg, st, mgr, bl)
	schedules.SetNotifier(func(sc store.Schedule, sessionID *uuid.UUID, status, summary string) {
		msg := schedule.FormatRunNotice(sc.Title, status, summary)
		if _, err := discordMgr.Notify(ctx, sessionID, msg); err != nil {
			log.Printf("schedule %s: discord notify: %v", sc.ID, err)
		}
	})
	go func() {
		if err := discordMgr.Start(); err != nil {
			log.Printf("start discord: %v", err)
			return
		}
		if _, ch := cfg.DiscordConfig(); ch != "" && discordMgr.Status().Connected {
			logs.Info("discord bridge active on channel %s", ch)
		}
	}()

	webFS, err := web.DistFS()
	if err != nil {
		log.Fatalf("embed web/dist: %v", err)
	}
	upd := updates.New(ctx, homeDir, version, cfg.Server.Managed)
	var restarting atomic.Bool
	upd.SetRuntime(mgr.ActiveCount, func(_ bool) {
		// A clean exit does not make a service manager start the new binary, so this process starts it.
		restarting.Store(true)
		shutdown()
	})
	srv := api.NewServer(ctx, api.Deps{
		Home: homeDir, Version: version, Restart: func() {
			restarting.Store(true)
			shutdown()
		},
		Updates: upd,
		Config:  cfg, Store: st, Agent: mgr, Wiki: w, Team: shared, Blobs: bl, Sites: reg.Sites, Push: push, Schedules: schedules, MCP: mcpServers, Plugins: pluginMgr, Peers: peerMgr, Discord: discordMgr, Logs: serverLog, Web: webFS,
	})
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		var wg sync.WaitGroup
		// A slow request must not delay saving where the sessions stopped, so both happen at once.
		wg.Go(func() {
			stop.step("web requests", func() {
				shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if httpSrv.Shutdown(shCtx) != nil {
					_ = httpSrv.Close()
				}
			})
		})
		wg.Go(func() {
			done := make(chan struct{})
			go func() {
				defer close(done)
				peerMgr.Shutdown()
				stop.step("sessions and their processes", mgr.Shutdown)
				stop.step("scheduled runs", schedules.Wait)
			}()
			t := time.NewTimer(15 * time.Second)
			defer t.Stop()
			select {
			case <-done:
			case <-t.C:
				log.Printf("shutdown: timed out waiting for background services to stop")
			}
		})
		wg.Wait()
		stop.step("database", st.Close)
	}()

	if !cfg.IsLoopback() && cfg.Server.AuthToken == "" {
		logs.Info("WARNING: %s is reachable from other machines and AUTH_TOKEN is empty; anyone who can connect can run commands here", cfg.Server.ListenAddr)
	}
	if err := cfg.CheckModel(); err != nil {
		logs.Info("chat is off for now: %v", err)
	}
	logs.Info("chaski listening on %s (workspace=%s)", cfg.Server.ListenAddr, cfg.Workspace.Path)
	err = httpSrv.Serve(listener)
	failed := !errors.Is(err, http.ErrServerClosed)
	if failed {
		log.Printf("http server: %v", err)
		shutdown()
	}
	<-stopped
	if failed {
		os.Exit(1)
	}
	if restarting.Load() {
		logs.Info("restarting")
		restart(environ)
	}
	logs.Info("stopped")
}

// restart replaces this process with a new one, which works with and without a service manager.
func restart(environ []string) {
	exe, err := os.Executable()
	if err == nil {
		err = syscall.Exec(exe, os.Args, environ)
	}
	log.Fatalf("restart: %v", err)
}

func localAPIURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "*" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// watchContextLimits keeps the models' context sizes in step with the endpoints in use. The first read is waited for
// briefly, so that no session starts with a guessed limit.
func watchContextLimits(ctx context.Context, cfg *config.Config, st *store.Store) {
	failing := map[string]bool{} // endpoints whose failure is already in the log
	read := func(timeout time.Duration) (mainOK bool) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		used := map[string]error{}
		for _, m := range cfg.Settings().Models {
			used[m.Endpoint] = nil
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, id := range slices.Collect(maps.Keys(used)) {
			wg.Go(func() {
				e, err := cfg.Endpoint(id)
				if err == nil && e.BaseURL == "" {
					return // reported at the start
				}
				var limits map[string]int
				if err == nil {
					limits, err = llm.NewEndpointClient(e).ContextLimits(ctx)
				}
				if err == nil {
					cfg.SetContextLimits(id, limits)
				}
				mu.Lock()
				defer mu.Unlock()
				used[id] = err
			})
		}
		wg.Wait()
		updated := false
		for id, err := range used {
			if err != nil && !failing[id] {
				log.Printf("read model limits of %s: %v", cmp.Or(id, "the main gateway"), err)
			}
			if err == nil {
				updated = true
			}
			failing[id] = err != nil
		}
		if updated && st != nil {
			if err := store.SaveState(ctx, st, "context_limits", cfg.ContextLimits()); err != nil {
				log.Printf("save context limits: %v", err)
			}
		}
		return used[""] == nil
	}
	go func() {
		ok := read(10 * time.Second)
		for {
			wait := 15 * time.Minute
			if !ok {
				wait = 10 * time.Second // the main gateway often starts together with Chaski
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			ok = read(15 * time.Second)
		}
	}()
}
