package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"chaski/internal/discord"

	"github.com/google/uuid"
)

// DiscordController applies live Discord bridge changes. Nil in tests.
type DiscordController interface {
	Apply(botToken, channelID string) error
	Status() discord.Status
	Notify(ctx context.Context, sessionID *uuid.UUID, text string) (bool, error)
}

// DiscordStatus is returned by GET/PUT/DELETE /api/config/discord. The bot token is never sent back.
type DiscordStatus struct {
	Enabled     bool   `json:"enabled"`
	TokenSet    bool   `json:"token_set"`
	ChannelID   string `json:"channel_id"`
	Connected   bool   `json:"connected"`
	BotUsername string `json:"bot_username,omitempty"`
	Error       string `json:"error,omitempty"`
}

var discordSnowflakeRe = regexp.MustCompile(`^\d{17,20}$`)

func (s *Server) discordStatus() DiscordStatus {
	tok, ch := s.cfg.DiscordConfig()
	out := DiscordStatus{
		Enabled:   tok != "" && ch != "",
		TokenSet:  tok != "",
		ChannelID: ch,
	}
	if s.discord != nil {
		st := s.discord.Status()
		out.Connected = st.Connected
		out.BotUsername = st.BotUsername
		out.Error = st.Error
	}
	return out
}

func (s *Server) handleGetDiscord(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.discordStatus())
}

func (s *Server) handlePutDiscord(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BotToken  string `json:"bot_token"`
		ChannelID string `json:"channel_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	curToken, curChannel := s.cfg.DiscordConfig()
	tok := strings.TrimSpace(body.BotToken)
	if tok == "" {
		tok = curToken
	}
	ch := strings.TrimSpace(body.ChannelID)
	if tok == "" {
		writeErr(w, http.StatusBadRequest, errors.New("bot token is required"))
		return
	}
	if !discordSnowflakeRe.MatchString(ch) {
		writeErr(w, http.StatusBadRequest, errors.New("channel ID must be a 17–20 digit Discord ID (enable Developer Mode in Discord, right-click the channel, and choose Copy Channel ID)"))
		return
	}
	if err := s.cfg.SetDiscord(tok, ch); err != nil {
		writeSettingsErr(w, err)
		return
	}
	if s.discord != nil {
		if err := s.discord.Apply(tok, ch); err != nil {
			_ = s.cfg.SetDiscord(curToken, curChannel)
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s.discordStatus())
}

func (s *Server) handleDeleteDiscord(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.SetDiscord("", ""); err != nil {
		writeSettingsErr(w, err)
		return
	}
	if s.discord != nil {
		_ = s.discord.Apply("", "")
	}
	writeJSON(w, http.StatusOK, s.discordStatus())
}
