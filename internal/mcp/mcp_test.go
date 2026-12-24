package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/blobs"
	"chaski/internal/store/storetest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMain doubles as the MCP server under test when started by one.
func TestMain(m *testing.M) {
	if os.Getenv("MCP_TEST_SERVER") == "" {
		os.Exit(m.Run())
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "test"}, nil)
	type in struct {
		Text string `json:"text"`
	}
	sdk.AddTool(s, &sdk.Tool{Name: "say.it", Description: "Echo", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}},
		func(_ context.Context, _ *sdk.CallToolRequest, a in) (*sdk.CallToolResult, any, error) {
			if a.Text == "die" {
				os.Exit(1)
			}
			var buf bytes.Buffer
			_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
			return &sdk.CallToolResult{Content: []sdk.Content{
				&sdk.TextContent{Text: a.Text + " " + os.Getenv("TOKEN")},
				&sdk.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"},
			}}, nil, nil
		})
	_ = s.Run(context.Background(), &sdk.StdioTransport{})
}

func TestServerLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	m := New(context.Background(), path, t.TempDir(), blobs.New(t.TempDir(), storetest.New(t)))
	t.Cleanup(m.Close)
	exe, _ := os.Executable()
	srv := Server{Command: exe, Env: map[string]string{"MCP_TEST_SERVER": "1", "TOKEN": "s3cret"}}
	if err := m.Save("bad name", srv); err == nil {
		t.Fatal("invalid names must be refused")
	}
	if err := m.Save("demo", srv); err != nil {
		t.Fatal(err)
	}
	st := m.List()[0]
	if st.State != "ready" || st.Server.Env["TOKEN"] != Hidden || len(st.Tools) != 1 {
		t.Fatalf("status = %+v", st)
	}
	spec := m.Tools()[0]
	if spec.Name != "mcp__demo__say_it" || !spec.ReadOnly || !strings.Contains(string(spec.Parameters), `"text"`) {
		t.Fatalf("spec = %+v", spec)
	}
	call := func(text string) (string, int, error) {
		args, _ := json.Marshal(map[string]string{"text": text})
		out, err := m.Call(context.Background(), spec.Name, args)
		return out.Text, len(out.Images), err
	}
	if text, images, err := call("hi"); err != nil || text != "hi s3cret" || images != 1 {
		t.Fatalf("%q %d %v", text, images, err)
	}
	// Saving the hidden value back must keep the secret, and a dead server must come back.
	if err := m.Save("demo", m.List()[0].Server); err != nil {
		t.Fatal(err)
	}
	if _, _, err := call("die"); err == nil {
		t.Fatal("expected an error from the dying server")
	}
	if text, _, err := call("back"); err != nil || text != "back s3cret" {
		t.Fatalf("%q %v", text, err)
	}
	if err := m.Remove("demo"); err != nil || len(m.List()) != 0 {
		t.Fatalf("err = %v", err)
	}
	if err := m.Save("gone", Server{Command: "/no/such/program"}); err != nil || m.List()[0].State != "failed" {
		t.Fatalf("a server that cannot start must be shown as failed: %v %+v", err, m.List())
	}
}
