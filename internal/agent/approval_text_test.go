package agent

import (
	"encoding/json"
	"testing"

	"chaski/internal/config"
)

func TestReviewText(t *testing.T) {
	mcp := config.ToolSpec{Handler: "mcp", Description: "Check the\n addon.\n\nParameters:\n- update"}
	cases := []struct {
		spec              config.ToolSpec
		args              string
		description, want string
	}{
		{mcp, `{}`, "Check the addon.", ""},
		{mcp, ``, "Check the addon.", ""},
		{mcp, `null`, "Check the addon.", ""},
		{mcp, `{"path":"a.txt","overwrite":true,"note":""}`, "Check the addon.", "note: \"\"\noverwrite: true\npath: a.txt"},
		{mcp, `{"code":"a\nb: c","n":null}`, "Check the addon.", "code:\n  a\n  b: c\nn: null"},
		{mcp, `not json`, "Check the addon.", "not json"},
		{config.ToolSpec{Handler: "builtin", Description: "Run"}, `{"command":"rm a"}`, "", "rm a"},
	}
	for _, tc := range cases {
		description, got := reviewText(tc.spec, json.RawMessage(tc.args))
		if description != tc.description || got != tc.want {
			t.Errorf("%s: %q, %q; want %q, %q", tc.args, description, got, tc.description, tc.want)
		}
	}
}
