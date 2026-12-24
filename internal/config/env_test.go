package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecretsAreTakenLiterally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const secret = `p@ss;w"ord\n: #${HOME}`
	t.Setenv("T_SECRET", secret)
	t.Setenv("T_STEPS", "7")
	t.Setenv("T_ON", "true")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("# $T_SECRET\nserver:\n  auth_token: \"${T_SECRET}\"\ndatabase:\n  dsn: x://${T_SECRET}@h\ndiscord:\n  channel_id: \"${T_STEPS}\"\n  bot_token: ${T_UNSET}\nagent:\n  max_steps: ${T_STEPS}\nui:\n  show_thinking: $T_ON\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.AuthToken != secret || cfg.Database.DSN != "x://"+secret+"@h" || cfg.Agent.MaxSteps != 7 || !cfg.UI.ShowThinking || cfg.Discord.ChannelID != "7" || cfg.Discord.BotToken != "" {
		t.Fatalf("%+v", cfg)
	}
	write("")
	if _, err := Load(path); err != nil {
		t.Fatalf("an empty file uses the defaults: %v", err)
	}
}
