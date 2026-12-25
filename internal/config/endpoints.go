package config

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

// Endpoint is an OpenAI-compatible model service with its own key. They are kept in endpoints.json, which only the owner
// can read, because config.yaml is not treated as a secret.
type Endpoint struct {
	Name string `json:"name"`
	// BaseURL includes the version, so that /chat/completions can follow it.
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key,omitempty"`
	// Provider is the service's ID in the public provider list; empty for one the user described.
	Provider string `json:"provider,omitempty"`
}

// ErrManaged is returned for endpoints on an instance whose models come from Chaski Relay.
var ErrManaged = errors.New("this instance is managed; its model services and keys are set in the Relay dashboard")

var notInID = regexp.MustCompile(`[^a-z0-9]+`)

// Endpoint returns a model endpoint. The empty ID is the gateway of config.yaml.
func (c *Config) Endpoint(id string) (Endpoint, error) {
	if id == "" {
		return Endpoint{Name: "Main gateway", BaseURL: gatewayBase(c.LiteLLM.BaseURL), APIKey: c.LiteLLM.APIKey}, nil
	}
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	e, ok := c.endpoints[id]
	if !ok {
		return Endpoint{}, fmt.Errorf("unknown model endpoint %q", id)
	}
	return e, nil
}

// Endpoints returns the added endpoints by ID, without the gateway of config.yaml.
func (c *Config) Endpoints() map[string]Endpoint {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return maps.Clone(c.endpoints)
}

// gatewayBase adds the version to the gateway's address, which is configured without it.
func gatewayBase(raw string) string {
	raw = strings.TrimSuffix(strings.TrimRight(raw, "/"), "/v1")
	if raw == "" {
		return ""
	}
	return raw + "/v1"
}

// Clean trims an endpoint's fields and checks them. A bare host the user typed gets the usual /v1.
func (e Endpoint) Clean() (Endpoint, error) {
	e.Name, e.APIKey = strings.TrimSpace(e.Name), strings.TrimSpace(e.APIKey)
	e.BaseURL = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(e.BaseURL), "/"), "/chat/completions")
	if e.Name == "" {
		return e, invalidError{errors.New("the endpoint needs a name")}
	}
	if e.BaseURL == "" {
		return e, invalidError{errors.New("the endpoint needs an address")}
	}
	if err := checkURL("The endpoint's", e.BaseURL); err != nil {
		return e, invalidError{err}
	}
	if strings.ContainsAny(e.APIKey, "\r\n") {
		return e, invalidError{errors.New("the API key must be a single line")}
	}
	if u, _ := url.Parse(e.BaseURL); u.Path == "" && e.Provider == "" {
		e.BaseURL += "/v1"
	}
	return e, nil
}

// SaveEndpoint stores a cleaned endpoint and returns its ID. An empty ID adds a new one.
func (c *Config) SaveEndpoint(id string, e Endpoint) (string, error) {
	if c.Server.Managed {
		return "", ErrManaged
	}
	c.sessionsMu.Lock()
	next := maps.Clone(c.endpoints)
	if next == nil {
		next = map[string]Endpoint{}
	}
	if id == "" {
		id = newEndpointID(e, next)
	} else if _, ok := next[id]; !ok {
		c.sessionsMu.Unlock()
		return "", invalidError{fmt.Errorf("unknown model endpoint %q", id)}
	}
	next[id] = e
	err := c.storeEndpointsLocked(next)
	c.sessionsMu.Unlock()
	if err == nil && c.OnSettings != nil {
		c.OnSettings()
	}
	return id, err
}

// RemoveEndpoint forgets an endpoint, its key, and its models. The default and coding agent models must be elsewhere.
func (c *Config) RemoveEndpoint(id string) error {
	_, err := c.Endpoint(id)
	if err != nil || id == "" {
		return invalidError{fmt.Errorf("unknown model endpoint %q", id)}
	}
	_, _, err = c.changeSettings(func(s Settings) (Settings, error) {
		models := map[string]ModelSetting{}
		for alias, m := range s.Models {
			if m.Endpoint != id {
				models[alias] = m
			}
		}
		if _, ok := models[s.DefaultAlias]; !ok {
			return s, errors.New("the default model uses this endpoint; choose and save another one first")
		}
		if _, ok := models[s.CodingAgentModelAlias]; !ok {
			return s, errors.New("the coding agent's model uses this endpoint; choose and save another one first")
		}
		s.Models = models
		fallbacks := []string{}
		for _, alias := range s.Fallbacks {
			if _, ok := models[alias]; ok {
				fallbacks = append(fallbacks, alias)
			}
		}
		s.Fallbacks = fallbacks
		return s, nil
	})
	if err != nil {
		return err
	}
	c.sessionsMu.Lock()
	next := maps.Clone(c.endpoints)
	delete(next, id)
	err = c.storeEndpointsLocked(next)
	c.sessionsMu.Unlock()
	if err == nil && c.OnSettings != nil {
		c.OnSettings()
	}
	return err
}

func newEndpointID(e Endpoint, taken map[string]Endpoint) string {
	base := e.Provider
	if base == "" {
		base = e.Name
	}
	base = strings.Trim(notInID.ReplaceAllString(strings.ToLower(base), "-"), "-")
	if base == "" {
		base = "endpoint"
	}
	id := base
	for n := 2; ; n++ {
		if _, ok := taken[id]; !ok {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

func (c *Config) storeEndpointsLocked(next map[string]Endpoint) error {
	if c.path == "" {
		return errors.New("no config file is loaded")
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	tmp, err := os.CreateTemp(dir, ".endpoints-*.json") // readable by the owner only
	if err != nil {
		return fmt.Errorf("save endpoints.json: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(append(raw, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("save endpoints.json: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, "endpoints.json")); err != nil {
		return fmt.Errorf("save endpoints.json: %w", err)
	}
	for id := range c.contextLimits {
		if id != "" && next[id] != c.endpoints[id] {
			delete(c.contextLimits, id)
		}
	}
	c.endpoints = next
	return nil
}

func loadEndpoints(path string) (map[string]Endpoint, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]Endpoint
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for id, e := range out {
		if id == "" {
			return nil, fmt.Errorf("%s: an endpoint has no ID", path)
		}
		if out[id], err = e.Clean(); err != nil {
			return nil, fmt.Errorf("%s: endpoint %q: %w", path, id, err)
		}
	}
	return out, nil
}
