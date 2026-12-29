package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPatchSettings(t *testing.T) {
	cfg, path := loadLive(t)
	notified := 0
	cfg.OnSettings = func() { notified++; cfg.Settings() }
	old, next, err := cfg.PatchSettings(json.RawMessage(`{"max_steps":7,"models":{"main":{"text_only":true},"fast":null,"code":{"model":"coder"}},"approvals":[{"action":"deny","tool":"execute"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Models) != 2 || old.Models["main"].TextOnly || old.MaxSteps == 7 {
		t.Errorf("old settings were modified: %+v", old)
	}
	if notified != 1 {
		t.Errorf("notified %d times", notified)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Settings{next, cfg.Settings(), reloaded.Settings()} {
		if s.MaxSteps != 7 || len(s.Models) != 2 || s.Models["main"] != (ModelSetting{"", "big", 32000, true}) || s.Models["code"].Model != "coder" {
			t.Errorf("settings: %+v", s)
		}
		// Nothing of the default rule that was first in the list may leak into the new one.
		if len(s.Approvals) != 1 || s.Approvals[0] != (ApprovalRule{Action: ActionDeny, Tool: "execute"}) {
			t.Errorf("approvals: %+v", s.Approvals)
		}
	}

	for _, bad := range []string{`{"max_step":7}`, `{"max_steps":0}`, `{"models":{"main":null}}`, `{"models":{"x":{"modle":"y"}}}`, `[]`, `null`, `"{}"`} {
		if _, _, err := cfg.PatchSettings(json.RawMessage(bad)); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, _, err := cfg.PatchSettings(json.RawMessage(`{"approvals":null}`)); err != nil || len(cfg.Settings().Approvals) != 1 {
		t.Errorf("null must not clear the approval rules: %v", err)
	}
}

func TestAppearanceSettings(t *testing.T) {
	cfg, path := loadLive(t)
	notified := 0
	cfg.OnSettings = func() { notified++ }

	if _, _, err := cfg.PatchSettings(json.RawMessage(`{"appearance":{"mode":"dark","color":"#3A6BE8","style":"soft","backdrop":"nasa","daily":true,"picture_color":"#112233","hidden":["wiki"]}}`)); err != nil {
		t.Fatal(err)
	}
	if notified != 1 {
		t.Errorf("expected 1 notification, got %d", notified)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Settings().Appearance
	want := &AppearanceConfig{
		Mode:         "dark",
		Color:        "#3A6BE8",
		Style:        "soft",
		Backdrop:     "nasa",
		Daily:        true,
		PictureColor: "#112233",
		Hidden:       []string{"wiki"},
	}
	if !appearanceEqual(got, want) {
		t.Fatalf("reloaded appearance = %+v, want %+v", got, want)
	}

	// A change to an appearance that is already set must reach the file too.
	old, next, err := cfg.PatchSettings(json.RawMessage(`{"appearance":{"color":"#445566","backdrop":"bing","hidden":["tasks"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !appearanceEqual(old.Appearance, want) {
		t.Errorf("the change altered the old appearance: %+v", old.Appearance)
	}
	if reloaded, err = Load(path); err != nil {
		t.Fatal(err)
	}
	want.Color, want.Backdrop, want.Hidden = "#445566", "bing", []string{"tasks"}
	if got := reloaded.Settings().Appearance; !appearanceEqual(got, want) || !appearanceEqual(next.Appearance, want) {
		t.Fatalf("appearance after a second change = %+v, want %+v", got, want)
	}

	for _, bad := range []string{
		`{"appearance":{"mode":"sepia"}}`,
		`{"appearance":{"color":"not-a-color"}}`,
		`{"appearance":{"backdrop":"flickr"}}`,
		`{"appearance":{"picture_color":"blue"}}`,
		`{"appearance":{"hidden":["bad$item"]}}`,
	} {
		if _, _, err := cfg.PatchSettings(json.RawMessage(bad)); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: expected ErrInvalidSettings, got %v", bad, err)
		}
	}
}

func TestSettingsApproval(t *testing.T) {
	c := &Config{}
	spec := ToolSpec{Name: SettingsTool, Handler: "builtin"}
	check := func(args string) (string, string) { return c.CheckApproval(spec, json.RawMessage(args)) }
	if got, _ := check(`{"action":"get"}`); got != ActionAllow {
		t.Errorf("get: %s", got)
	}
	got, general := check(`{"action":"update","set":{"max_steps":7}}`)
	if got != ActionAsk {
		t.Errorf("update: %s", got)
	}
	for _, args := range []string{`{"action":"update","set":{"approvals":[]}}`, `{"action":"update","set":{"Approvals":[]}}`} {
		if got, reason := check(args); got != ActionAsk || reason == general {
			t.Errorf("%s: %s, %q", args, got, reason)
		}
	}
	if got, _ := check(`{"action":"get","command":"ls"}`); got != ActionAsk {
		t.Errorf("a malformed call must not pass as a read: %s", got)
	}
}

func TestStepCheckSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	load := func(yaml string) *Config {
		t.Helper()
		if yaml != "" {
			if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	check := func(c *Config, mode string, steps int) {
		t.Helper()
		if s := c.Settings(); s.StepCheck != mode || s.MaxSteps != steps {
			t.Fatalf("got %s every %d, want %s every %d", s.StepCheck, s.MaxSteps, mode, steps)
		}
	}
	check(load("agent:\n  max_steps: 40\n"), StepsPause, 40)
	c := load("agent: {}\n")
	check(c, StepsOff, 250)
	// Only the number changes, which must not turn the limit on.
	if err := c.ChangeSettings(func(s Settings) (Settings, error) { s.MaxSteps = 77; return s, nil }); err != nil {
		t.Fatal(err)
	}
	check(load(""), StepsOff, 77)
	if err := os.WriteFile(path, []byte("agent:\n  step_check: never\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("an unknown step_check was accepted")
	}
}
