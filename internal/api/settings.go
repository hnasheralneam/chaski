package api

import (
	"encoding/json"
	"net/http"

	"chaski/internal/config"
)

// systemInfo describes startup configuration. Secrets are reported only as set or not set.
type systemInfo struct {
	ListenAddr       string            `json:"listen_addr"`
	Loopback         bool              `json:"loopback"`
	AuthRequired     bool              `json:"auth_required"`
	GatewayURL       string            `json:"gateway_url"`
	GatewayKeySet    bool              `json:"gateway_key_set"`
	WorkspacePath    string            `json:"workspace_path"`
	ConfigDir        string            `json:"config_dir"`
	DiscordEnabled   bool              `json:"discord_enabled"`
	Managed          bool              `json:"managed,omitempty"`
	RelayURL         string            `json:"relay_url,omitempty"`
	UnavailableTools map[string]string `json:"unavailable_tools"`
	// ModelProblem says why no chat can start, while there is no usable default model.
	ModelProblem string `json:"model_problem,omitempty"`
}

type settingsResponse struct {
	Settings  config.Settings `json:"settings"`
	System    systemInfo      `json:"system"`
	Endpoints []endpointInfo  `json:"endpoints"`
	// ContextLimits are what the endpoints report, by endpoint ID and model name.
	ContextLimits map[string]map[string]int `json:"context_limits"`
	// EffortLevels lists the reasoning efforts of models known to accept only some, by alias.
	EffortLevels map[string][]string `json:"effort_levels"`
}

func (s *Server) settingsResponse() settingsResponse {
	settings := s.cfg.Settings()
	levels := map[string][]string{}
	if s.agent != nil {
		for alias, m := range settings.Models {
			if l := s.agent.EffortLevels(m.Endpoint, m.Model); l != nil {
				levels[alias] = l
			}
		}
	}
	problem := ""
	if err := s.cfg.CheckModel(); err != nil {
		problem = err.Error()
	}
	return settingsResponse{
		Settings:      settings,
		Endpoints:     s.endpointList(),
		ContextLimits: s.cfg.ContextLimits(),
		EffortLevels:  levels,
		System: systemInfo{
			ListenAddr:       s.cfg.Server.ListenAddr,
			Loopback:         s.cfg.IsLoopback(),
			AuthRequired:     s.cfg.Server.AuthToken != "",
			GatewayURL:       s.cfg.LiteLLM.BaseURL,
			GatewayKeySet:    s.cfg.LiteLLM.APIKey != "",
			WorkspacePath:    s.cfg.Workspace.Path,
			ConfigDir:        s.cfg.Workspace.ConfigDir,
			DiscordEnabled:   s.cfg.Discord.BotToken != "" && s.cfg.Discord.ChannelID != "",
			Managed:          s.cfg.Server.Managed,
			RelayURL:         s.cfg.Server.RelayURL,
			UnavailableTools: s.cfg.UnavailableTools(),
			ModelProblem:     problem,
		},
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

// handleActivity reports whether sessions are actively running so an external orchestrator can reap idle instances safely.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	activeRuns := 0
	if s.store != nil {
		if ids, err := s.store.ActiveSessionIDs(r.Context()); err == nil {
			activeRuns = len(ids)
		}
	}
	hasSchedules := false
	if s.store != nil {
		if scheds, err := s.store.ListSchedules(r.Context()); err == nil {
			for _, sc := range scheds {
				if sc.Enabled {
					hasSchedules = true
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active_runs":   activeRuns,
		"has_schedules": hasSchedules,
	})
}

// handlePutSettings accepts any subset of the settings; omitted fields keep their value.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	next := s.cfg.Settings()
	models := next.Models
	// Decoding merges into an existing map, which would make removed aliases reappear.
	next.Models = nil
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if next.Models == nil {
		next.Models = models
	}
	if err := s.cfg.UpdateSettings(next); err != nil {
		writeSettingsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponse())
}
