package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// SettingsTool is the built-in tool that reads and changes the live settings.
const SettingsTool = "settings"

// SettingsCall is the arguments of SettingsTool. CheckApproval and the tool both read them through ParseSettingsCall,
// so what is approved is what runs.
type SettingsCall struct {
	Action string          `json:"action"`
	Set    json.RawMessage `json:"set"`
}

// settingsPatch is a partial Settings. Models are merged by alias; the other lists are replaced.
type settingsPatch struct {
	*Settings
	LegacyAlias *string                    `json:"pi_model_alias"`
	CodingAlias *string                    `json:"coding_agent_model_alias"`
	Models      map[string]json.RawMessage `json:"models"`
	Approvals   *[]ApprovalRule            `json:"approvals"`
}

// ParseSettingsCall rejects unknown fields, so that a call cannot carry a misleading "command" or "path", which
// CallSubject would show for approval in place of the change.
func ParseSettingsCall(args json.RawMessage) (SettingsCall, error) {
	var call SettingsCall
	err := decodeStrict(args, &call)
	return call, err
}

// PatchSettings changes only the settings named in set and returns the settings before and after.
func (c *Config) PatchSettings(set json.RawMessage) (old, next Settings, err error) {
	return c.changeSettings(func(s Settings) (Settings, error) { return s.patched(set) })
}

// patched returns s with the settings named in set replaced.
func (s Settings) patched(set json.RawMessage) (Settings, error) {
	models := make(map[string]ModelSetting, len(s.Models))
	for alias, m := range s.Models {
		models[alias] = m
	}
	s.Fallbacks = slices.Clone(s.Fallbacks) // decoding reuses the slice, which the settings before the change still hold
	p := settingsPatch{Settings: &s}
	if err := decodeStrict(set, &p); err != nil {
		return s, err
	}
	if p.CodingAlias != nil {
		s.CodingAgentModelAlias = *p.CodingAlias
	} else if p.LegacyAlias != nil {
		s.CodingAgentModelAlias = *p.LegacyAlias
	}
	for alias, raw := range p.Models {
		if string(raw) == "null" {
			delete(models, alias)
			continue
		}
		m := models[alias]
		if err := decodeStrict(raw, &m); err != nil {
			return s, fmt.Errorf("model %q: %w", alias, err)
		}
		models[alias] = m
	}
	s.Models = models
	if p.Approvals != nil {
		s.Approvals = *p.Approvals
	}
	return s, nil
}

// settingsApproval decides on a settings call no rule matches. Changing the approval rules has its own reason, so
// allowing other changes for a session never covers it.
func settingsApproval(args json.RawMessage) (action, reason string) {
	call, err := ParseSettingsCall(args)
	if err == nil && call.Action == "get" {
		return ActionAllow, ""
	}
	var p struct {
		Approvals json.RawMessage `json:"approvals"`
	}
	if json.Unmarshal(call.Set, &p) == nil && p.Approvals != nil {
		return ActionAsk, "Changes what Chaski may do without asking"
	}
	return ActionAsk, "Changes Chaski's settings"
}

func decodeStrict(raw json.RawMessage, v any) error {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return errors.New("expected a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
