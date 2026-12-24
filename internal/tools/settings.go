package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"chaski/internal/config"
)

// runSettings reads or changes the live settings. Whether a change needs approval is decided before it runs.
func (r *Registry) runSettings(_ context.Context, _ ExecContext, args json.RawMessage) (Output, error) {
	call, err := config.ParseSettingsCall(args)
	if err != nil {
		return Output{}, fmt.Errorf("invalid arguments: %w", err)
	}
	switch call.Action {
	case "get":
		return Text(describeSettings(r.cfg.Settings(), nil))
	case "update":
		if len(call.Set) == 0 {
			return Output{}, fmt.Errorf(`update needs "set" with the settings to change`)
		}
		old, next, err := r.cfg.PatchSettings(call.Set)
		if err != nil {
			return Output{}, err
		}
		changes, err := describeSettings(next, &old)
		if err == nil && changes == "" {
			return Output{Text: "Nothing changed: the settings already had these values."}, nil
		}
		return Text("Saved.\n"+changes, err)
	}
	return Output{}, fmt.Errorf("unknown action %q; use get or update", call.Action)
}

// describeSettings lists one setting per line. With old, it lists only those that differ from it.
func describeSettings(s config.Settings, old *config.Settings) (string, error) {
	now, err := settingValues(s)
	if err != nil {
		return "", err
	}
	var before map[string]json.RawMessage
	if old != nil {
		if before, err = settingValues(*old); err != nil {
			return "", err
		}
	}
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(now)) {
		switch {
		case old == nil:
			lines = append(lines, fmt.Sprintf("%s: %s", name, now[name]))
		case !bytes.Equal(before[name], now[name]):
			lines = append(lines, fmt.Sprintf("%s: %s (was %s)", name, now[name], before[name]))
		}
	}
	return strings.Join(lines, "\n"), nil
}

func settingValues(s config.Settings) (map[string]json.RawMessage, error) {
	raw, err := config.CanonicalJSON(s)
	if err != nil {
		return nil, err
	}
	var values map[string]json.RawMessage
	return values, json.Unmarshal(raw, &values)
}
