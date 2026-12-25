package config

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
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
