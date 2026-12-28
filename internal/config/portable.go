package config

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// machineSections of config.yaml describe the machine rather than the user's choices. They stay behind when an
// installation moves.
var machineSections = []string{"server", "database", "workspace"}

// MachineEnv reports whether a variable of .env belongs to the machine rather than to the user's choices.
func MachineEnv(name string) bool {
	return name == "DATABASE_URL" || name == "AUTH_TOKEN" || strings.HasPrefix(name, "CHASKI_") || strings.HasPrefix(name, "DESKTOP_")
}

// PortableYAML returns config.yaml for another machine: without the sections about this one, and with the values that
// ${NAME} stands for when NAME is not already carried in exportedEnv (the backup's .env), since the other machine may
// set its environment differently.
func (c *Config) PortableYAML(raw []byte, exportedEnv map[string]string) ([]byte, error) {
	doc, err := parseMapping(raw)
	if err != nil {
		return nil, err
	}
	gateway, _ := c.Endpoint("")
	botToken, channel := c.DiscordConfig()
	known := map[string]string{ // taken out of the environment at the start, or changed since
		"LITELLM_API_KEY": gateway.APIKey, "DISCORD_BOT_TOKEN": botToken, "DISCORD_CHANNEL_ID": channel,
		"FIRECRAWL_API_KEY": c.Search.FirecrawlAPIKey,
	}
	for _, name := range machineSections {
		removeKey(doc.Content[0], name)
	}
	fillEnv(doc, func(name string) string {
		if exportedEnv[name] != "" {
			return ""
		}
		if v := known[name]; v != "" {
			return v
		}
		return Getenv(name)
	})
	return encodeYAML(doc)
}

// AdoptYAML returns the config.yaml of another machine with this machine's own sections in it.
func AdoptYAML(imported, own []byte) ([]byte, error) {
	doc, err := parseMapping(imported)
	if err != nil {
		return nil, err
	}
	mine, err := parseMapping(own)
	if err != nil {
		return nil, err
	}
	to, from := doc.Content[0], mine.Content[0]
	for _, name := range machineSections {
		removeKey(to, name)
		for i := 0; i+1 < len(from.Content); i += 2 {
			if from.Content[i].Value == name {
				key := *from.Content[i]
				key.HeadComment = "" // avoid dragging the file header comment down into the middle of config.yaml
				to.Content = append(to.Content, &key, from.Content[i+1])
			}
		}
	}
	return encodeYAML(doc)
}

func parseMapping(raw []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse config.yaml: %w", err)
	}
	if doc.IsZero() {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("parse config.yaml: expected settings by name")
	}
	return &doc, nil
}

func removeKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = slices.Delete(m.Content, i, i+2)
			return
		}
	}
}

func encodeYAML(doc *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return b.Bytes(), enc.Close()
}

// fillEnv is expandEnv, but keeps a reference that has no value here, or one with a $ in it, which would be read as
// another reference.
func fillEnv(n *yaml.Node, value func(string) string) {
	if n.Kind == yaml.ScalarNode {
		filled := os.Expand(n.Value, func(name string) string {
			if v := value(name); v != "" && !strings.Contains(v, "$") {
				return v
			}
			return "${" + name + "}"
		})
		if filled != n.Value {
			n.Value = filled
			if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
				n.Tag = ""
			}
		}
	}
	for _, c := range n.Content {
		fillEnv(c, value)
	}
}
