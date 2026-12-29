package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/team"
)

// systemInfo describes startup configuration. Secrets are reported only as set or not set.
type systemInfo struct {
	ListenAddr         string            `json:"listen_addr"`
	Loopback           bool              `json:"loopback"`
	AuthRequired       bool              `json:"auth_required"`
	GatewayURL         string            `json:"gateway_url"`
	GatewayKeySet      bool              `json:"gateway_key_set"`
	WorkspacePath      string            `json:"workspace_path"`
	ConfigDir          string            `json:"config_dir"`
	DiscordEnabled     bool              `json:"discord_enabled"`
	DiscordTokenSet    bool              `json:"discord_token_set"`
	DiscordChannelID   string            `json:"discord_channel_id,omitempty"`
	Managed            bool              `json:"managed,omitempty"`
	EnterpriseURL      string            `json:"enterprise_url,omitempty"`
	RelayURL           string            `json:"relay_url,omitempty"`
	Team               *team.Info        `json:"team,omitempty"`
	InstalledHarnesses []string          `json:"installed_harnesses"`
	UnavailableTools   map[string]string `json:"unavailable_tools"`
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
	var teamInfo *team.Info
	if s.team != nil {
		ti := s.team.Info()
		if ti.Username != "" || len(ti.Spaces) > 0 || ti.ConsoleURL != "" {
			teamInfo = &ti
		}
	}
	enterpriseURL := s.cfg.Server.RelayURL
	if teamInfo != nil && teamInfo.ConsoleURL != "" {
		enterpriseURL = teamInfo.ConsoleURL
	}
	discordToken, discordChannel := s.cfg.DiscordConfig()
	return settingsResponse{
		Settings:      settings,
		Endpoints:     s.endpointList(),
		ContextLimits: s.cfg.ContextLimits(),
		EffortLevels:  levels,
		System: systemInfo{
			ListenAddr:         s.cfg.Server.ListenAddr,
			Loopback:           s.cfg.IsLoopback(),
			AuthRequired:       s.cfg.AuthToken() != "",
			GatewayURL:         s.cfg.LiteLLM.BaseURL,
			GatewayKeySet:      s.cfg.LiteLLM.APIKey != "",
			WorkspacePath:      s.cfg.Workspace.Path,
			ConfigDir:          s.cfg.Workspace.ConfigDir,
			DiscordEnabled:     discordToken != "" && discordChannel != "",
			DiscordTokenSet:    discordToken != "",
			DiscordChannelID:   discordChannel,
			Managed:            s.cfg.Server.Managed,
			EnterpriseURL:      enterpriseURL,
			RelayURL:           enterpriseURL,
			Team:               teamInfo,
			InstalledHarnesses: s.cfg.InstalledHarnesses(),
			UnavailableTools:   s.cfg.UnavailableTools(),
			ModelProblem:       problem,
		},
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

// handleActivity reports whether sessions are actively running so an external orchestrator can reap idle instances safely.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	// An instance that cannot tell must not look idle, or it is stopped in the middle of its work.
	unknown := func(err error) {
		log.Printf("activity: %v", err)
		writeErr(w, http.StatusServiceUnavailable, errors.New("activity is unknown"))
	}
	activeRuns := 0
	if s.store != nil {
		ids, err := s.store.ActiveSessionIDs(r.Context())
		if err != nil {
			unknown(err)
			return
		}
		activeRuns = len(ids)
	}
	if s.agent != nil {
		activeRuns += s.agent.RunningJobs()
	}
	hasSchedules := false
	if s.store != nil {
		scheds, err := s.store.ListSchedules(r.Context())
		if err != nil {
			unknown(err)
			return
		}
		hasSchedules = slices.ContainsFunc(scheds, func(sc store.Schedule) bool { return sc.Enabled })
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active_runs":   activeRuns,
		"has_schedules": hasSchedules,
	})
}

// handlePutSettings accepts any subset of the settings; omitted fields keep their value.
func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	err = s.cfg.ChangeSettings(func(cur config.Settings) (config.Settings, error) {
		next := cur
		// Decoding merges into an existing map or list, which would make removed aliases reappear and give new rules
		// the fields of old ones.
		next.Models, next.Approvals = nil, nil
		patch := struct {
			*config.Settings
			Alias *string `json:"coding_agent_model_alias"`
		}{Settings: &next}
		if err := json.Unmarshal(raw, &patch); err != nil {
			return config.Settings{}, err
		}
		if next.Models == nil {
			next.Models = cur.Models
		}
		if next.Approvals == nil {
			next.Approvals = cur.Approvals
		}
		if patch.Alias != nil {
			next.CodingAgentModelAlias = *patch.Alias
		}
		return next, nil
	})
	if err != nil {
		writeSettingsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponse())
}
