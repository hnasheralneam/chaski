package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var secretNamePat = regexp.MustCompile(`(?i)(secret|token|pass|key|auth|credential|dsn)`)

// IsSecretName reports whether an environment variable or header name looks like a credential.
func IsSecretName(name string) bool {
	return secretNamePat.MatchString(name)
}

// CheckFilePermissions reports when an existing file is readable or writable by group or others.
func CheckFilePermissions(path string) (os.FileMode, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	perm := info.Mode().Perm()
	return perm, perm&0o077 != 0
}

// env tracks variables that need care beyond the process environment.
var env = struct {
	sync.RWMutex
	hidden   map[string]string // taken out of the process environment by HideEnv
	fromFile map[string]bool   // set by LoadDotEnv, so a newer value in the file replaces them
}{hidden: map[string]string{}, fromFile: map[string]bool{}}

// ReadDotEnv parses a .env file. A missing file is empty, and the first of several entries for a name counts.
func ReadDotEnv(path string) (map[string]string, error) {
	vars := map[string]string{}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return vars, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, dup := vars[k]; !dup {
			vars[k] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return vars, sc.Err()
}

var dotEnvMu sync.Mutex // one SetDotEnv at a time

// SetDotEnv replaces the entry for a name in a .env file, or adds it. Everything else in the file stays.
func SetDotEnv(path, name, value string) error {
	if strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s must be a single line", name)
	}
	dotEnvMu.Lock()
	defer dotEnvMu.Unlock()
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var b strings.Builder
	set := false
	for line := range strings.Lines(string(raw)) {
		if k, _, ok := strings.Cut(line, "="); !ok || strings.TrimSpace(k) != name {
			b.WriteString(strings.TrimSuffix(line, "\n") + "\n")
		} else if !set {
			set = true
			b.WriteString(name + "=" + value + "\n")
		}
	}
	if !set {
		b.WriteString(name + "=" + value + "\n")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".env-*") // readable by the owner only
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(b.String())
	if err := errors.Join(werr, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// LoadDotEnv populates unset environment variables from a .env file if present.
func LoadDotEnv(path string) error {
	vars, err := ReadDotEnv(path)
	if err != nil {
		return err
	}
	env.Lock()
	defer env.Unlock()
	for k, v := range vars {
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
			env.fromFile[k] = true
		}
	}
	return nil
}

// HideEnv takes a variable out of the process environment, which every command inherits. Getenv still finds it.
func HideEnv(name string) {
	env.Lock()
	defer env.Unlock()
	if v, ok := os.LookupEnv(name); ok {
		env.hidden[name] = v
		_ = os.Unsetenv(name)
	}
}

// Getenv is os.Getenv, including hidden variables.
func Getenv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	env.RLock()
	defer env.RUnlock()
	return env.hidden[name]
}

// CurrentEnv returns a variable's value given the present content of .env. The real environment wins, as in LoadDotEnv.
func CurrentEnv(name string, dotEnv map[string]string) string {
	env.RLock()
	fromFile := env.fromFile[name]
	env.RUnlock()
	if v := Getenv(name); v != "" && !fromFile {
		return v
	}
	return dotEnv[name]
}
