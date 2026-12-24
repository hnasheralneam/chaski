package config

import "gopkg.in/yaml.v3"

// AutoTitleMode reports when new sessions are named: "start", "completion", or "off".
func (c *Config) AutoTitleMode() string {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	if c.Sessions.AutoTitleMode == "" {
		return "completion"
	}
	return c.Sessions.AutoTitleMode
}

// child returns the value node for key in mapping m, adding it if missing.
func child(m *yaml.Node, key string, kind yaml.Kind) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			if m.Content[i+1].Kind != kind {
				*m.Content[i+1] = yaml.Node{Kind: kind}
			}
			return m.Content[i+1]
		}
	}
	v := &yaml.Node{Kind: kind}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
	return v
}
