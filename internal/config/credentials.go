package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// CredentialField is one value of a credential. Its name is the environment variable that commands get it in.
type CredentialField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Secret values are redacted from what the model sees. Others, such as a host name, would only garble it.
	Secret bool `json:"secret"`
}

// Credential is something the user saved for commands to use, such as the address and token of a server. They are kept
// in credentials.json, which only the owner can read.
type Credential struct {
	Fields    []CredentialField `json:"fields"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// CredentialInfo describes a credential without its values.
type CredentialInfo struct {
	Name      string    `json:"name"`
	Fields    []string  `json:"fields"`
	UpdatedAt time.Time `json:"updated_at"`
}

var (
	credentialName  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	credentialField = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

// CheckCredentialNames says what is wrong with the names of a credential and its fields, if anything.
func CheckCredentialNames(name string, fields []string) error {
	if !credentialName.MatchString(name) {
		return errors.New("a credential's name takes lowercase letters, digits, - and _")
	}
	if len(fields) == 0 {
		return errors.New("a credential needs at least one field")
	}
	for i, f := range fields {
		if !credentialField.MatchString(f) {
			return fmt.Errorf("field %q must be an environment variable name such as PROXMOX_TOKEN", f)
		}
		if slices.Contains(fields[:i], f) {
			return fmt.Errorf("field %s is listed twice", f)
		}
	}
	return nil
}

// Credentials lists the saved credentials by name.
func (c *Config) Credentials() []CredentialInfo {
	c.credentialsMu.RLock()
	defer c.credentialsMu.RUnlock()
	out := []CredentialInfo{}
	for _, name := range slices.Sorted(maps.Keys(c.credentials)) {
		cred := c.credentials[name]
		info := CredentialInfo{Name: name, UpdatedAt: cred.UpdatedAt}
		for _, f := range cred.Fields {
			info.Fields = append(info.Fields, f.Name)
		}
		out = append(out, info)
	}
	return out
}

// CredentialContext tells the model which credentials there are, but not their values.
func (c *Config) CredentialContext() string {
	var parts []string
	for _, cred := range c.Credentials() {
		parts = append(parts, fmt.Sprintf("%s (%s)", cred.Name, strings.Join(cred.Fields, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "[Saved credentials for execute: " + strings.Join(parts, "; ") + "]"
}

// SaveCredential adds a credential, or changes the given fields of the one with that name.
func (c *Config) SaveCredential(name string, fields []CredentialField) error {
	var names []string
	for _, f := range fields {
		names = append(names, f.Name)
		if f.Value == "" {
			return invalidError{fmt.Errorf("%s is empty", f.Name)}
		}
		if strings.ContainsAny(f.Value, "\x00\r\n") {
			return invalidError{fmt.Errorf("%s must be a single line", f.Name)}
		}
	}
	if err := CheckCredentialNames(name, names); err != nil {
		return invalidError{err}
	}
	return c.changeCredentials(func(next map[string]Credential) error {
		kept := slices.DeleteFunc(slices.Clone(next[name].Fields), func(f CredentialField) bool { return slices.Contains(names, f.Name) })
		next[name] = Credential{Fields: append(kept, fields...), UpdatedAt: time.Now()}
		return nil
	})
}

// RemoveCredential forgets a credential and its values.
func (c *Config) RemoveCredential(name string) error {
	return c.changeCredentials(func(next map[string]Credential) error {
		if _, ok := next[name]; !ok {
			return invalidError{fmt.Errorf("there is no credential named %q", name)}
		}
		delete(next, name)
		return nil
	})
}

// CredentialEnv returns the KEY=VALUE entries of the named credentials.
func (c *Config) CredentialEnv(names []string) ([]string, error) {
	c.credentialsMu.RLock()
	defer c.credentialsMu.RUnlock()
	var env []string
	for _, name := range names {
		cred, ok := c.credentials[name]
		if !ok {
			if strings.ContainsAny(name, "\"[]{}") {
				return nil, fmt.Errorf("invalid credential name %q: pass credentials as a JSON array of plain names, e.g. [\"name1\", \"name2\"]", name)
			}
			return nil, fmt.Errorf("there is no credential named %q; ask for it with request_credential", name)
		}
		for _, f := range cred.Fields {
			env = append(env, f.Name+"="+f.Value)
		}
	}
	return env, nil
}

func (c *Config) credentialSecrets() []string {
	c.credentialsMu.RLock()
	defer c.credentialsMu.RUnlock()
	var out []string
	for _, cred := range c.credentials {
		for _, f := range cred.Fields {
			if f.Secret {
				out = append(out, f.Value)
			}
		}
	}
	return out
}

func (c *Config) changeCredentials(change func(next map[string]Credential) error) error {
	c.credentialsMu.Lock()
	next := maps.Clone(c.credentials)
	if next == nil {
		next = map[string]Credential{}
	}
	err := change(next)
	if err == nil {
		err = c.writePrivate("credentials.json", next)
	}
	if err == nil {
		c.credentials = next
	}
	c.credentialsMu.Unlock()
	if err == nil && c.OnSettings != nil {
		c.OnSettings()
	}
	return err
}

// writePrivate replaces a JSON file next to config.yaml that only the owner can read.
func (c *Config) writePrivate(name string, v any) error {
	if c.path == "" {
		return errors.New("no config file is loaded")
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	tmp, err := os.CreateTemp(dir, "."+strings.TrimSuffix(name, ".json")+"-*.json") // readable by the owner only
	if err != nil {
		return fmt.Errorf("save %s: %w", name, err)
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(append(raw, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("save %s: %w", name, err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("save %s: %w", name, err)
	}
	return nil
}

func loadCredentials(path string) (map[string]Credential, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]Credential
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}
