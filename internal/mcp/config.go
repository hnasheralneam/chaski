package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Server is one entry of mcp.json, in the format other MCP clients use. It has either a command or a URL.
type Server struct {
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`

	plugin  bool // asked for by a plugin, with final values
	managed bool // shared by the organization, so not in mcp.json
}

// expand fills in ${NAME} with get. A plugin's values are left alone, or they could name variables it did not declare.
func (s Server) expand(raw string, get func(string) string) string {
	if s.plugin {
		return raw
	}
	return os.Expand(raw, get)
}

type file struct {
	Servers map[string]Server `json:"mcpServers"`
}

// Hidden stands for a secret value sent to a client. Saving it back keeps the stored value.
const Hidden = "••••••"

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,30}$`)

func (s Server) validate(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("a server name may only use letters, digits, and dashes, up to 31 characters")
	}
	if (s.Command == "") == (s.URL == "") {
		return errors.New("an MCP server needs either a command or a URL")
	}
	if s.URL != "" {
		if u, err := url.Parse(s.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("the MCP server address must be an http or https URL")
		}
	}
	return nil
}

// masked hides values that are not ${VAR} references.
func masked(in map[string]string) map[string]string {
	out := maps.Clone(in)
	for k, v := range out {
		if v != "" && !strings.HasPrefix(v, "${") {
			out[k] = Hidden
		}
	}
	return out
}

func unmask(next, old map[string]string) {
	for k, v := range next {
		if v == Hidden {
			next[k] = old[k]
		}
	}
}

func load(path string) (map[string]Server, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Server{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if f.Servers == nil {
		f.Servers = map[string]Server{}
	}
	return f.Servers, nil
}

func save(path string, servers map[string]Server) error {
	raw, err := json.MarshalIndent(file{Servers: servers}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mcp-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(append(raw, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
