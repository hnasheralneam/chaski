package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"chaski/internal/agent"
	"chaski/internal/api"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/discord"
	"chaski/internal/llm"
	"chaski/internal/mcp"
	"chaski/internal/memory"
	"chaski/internal/notify"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/tools"
	"chaski/internal/wiki"
	"chaski/web"
)

func main() {
	home := flag.String("home", "", "path to CHASKI_HOME directory holding config and agent data (default: $CHASKI_HOME or ./data)")
	flag.Parse()

	cfg, err := config.LoadFromHome(*home)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.New(ctx, cfg.Database.DSN)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	defer st.Close()

	w, err := wiki.New(cfg.Workspace.Path)
	if err != nil {
		log.Fatalf("init wiki: %v", err)
	}

	llmClient := llm.NewClient(cfg.LiteLLM.BaseURL, cfg.LiteLLM.APIKey)
	bl := blobs.New(filepath.Join(cfg.Workspace.Path, ".chaski", "blobs"), st)
	llmClient.Images = bl.DataURL
	watchContextLimits(ctx, cfg, llmClient)
	reg := tools.NewRegistry(cfg, st, w, bl)
	mgr := agent.NewManager(cfg, st, llmClient, reg, w)
	mgr.SetCompactor(compaction.New(cfg, st, llmClient))

	mcpServers := mcp.New(ctx, filepath.Join(cfg.Workspace.ConfigDir, "mcp.json"), cfg.Workspace.Path, bl)
	defer mcpServers.Close()
	reg.MCP, cfg.ExtraTools = mcpServers.Call, mcpServers.Tools
	if err := mcpServers.Start(); err != nil {
		log.Fatalf("mcp servers: %v", err)
	}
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
	if err := schedules.Start(); err != nil {
		log.Fatalf("start schedules: %v", err)
	}
	memory.New(cfg, st, llmClient, w).Start(ctx)
	for name, reason := range cfg.UnavailableTools() {
		log.Printf("tool %s is off: %s", name, reason)
	}

	if cfg.Discord.BotToken != "" && cfg.Discord.ChannelID != "" {
		bridge, err := discord.New(cfg, st, mgr, bl)
		if err != nil {
			log.Fatalf("init discord: %v", err)
		}
		if err := bridge.Start(ctx); err != nil {
			log.Fatalf("start discord: %v", err)
		}
		log.Printf("discord bridge active on channel %s", cfg.Discord.ChannelID)
	}

	webFS, err := web.DistFS()
	if err != nil {
		log.Fatalf("embed web/dist: %v", err)
	}
	srv := api.NewServer(ctx, api.Deps{
		Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: bl, Push: push, Schedules: schedules, MCP: mcpServers, Web: webFS,
	})
	httpSrv := &http.Server{Addr: cfg.Server.ListenAddr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shCtx)
		mgr.Shutdown()
	}()

	if !cfg.IsLoopback() && cfg.Server.AuthToken == "" {
		log.Printf("WARNING: %s is reachable from other machines and AUTH_TOKEN is empty; anyone who can connect can run commands here", cfg.Server.ListenAddr)
	}
	log.Printf("chaski listening on %s (workspace=%s)", cfg.Server.ListenAddr, cfg.Workspace.Path)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
	<-stopped
}

// watchContextLimits keeps the models' context sizes in step with the gateway. The first read is waited for briefly,
// so that no session starts with a guessed limit.
func watchContextLimits(ctx context.Context, cfg *config.Config, client *llm.Client) {
	read := func(timeout time.Duration) bool {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		limits, err := client.ContextLimits(ctx)
		if err != nil {
			log.Printf("read model limits: %v", err)
			return false
		}
		cfg.SetContextLimits(limits)
		return true
	}
	ok := read(10 * time.Second)
	go func() {
		for {
			wait := 15 * time.Minute
			if !ok {
				wait = 10 * time.Second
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
