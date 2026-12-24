package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"chaski/internal/llm"
	"chaski/internal/store"

	"github.com/google/uuid"
)

type event struct {
	kind      string
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   string `json:"content"`
}

func (r *run) events(id uuid.UUID) []event {
	list, _ := r.store.ListEvents(context.Background(), id)
	out := make([]event, len(list))
	for i, ev := range list {
		_ = json.Unmarshal(ev.Payload, &out[i])
		out[i].kind = ev.Kind
	}
	return out
}

// calls lists the arguments of every call to a tool; an empty name matches all tools.
func (r *run) calls(tool string) []string {
	var out []string
	for _, ev := range r.events(r.session) {
		if ev.kind == store.KindToolCall && (tool == "" || ev.Name == tool) {
			out = append(out, ev.Arguments)
		}
	}
	return out
}

func (r *run) count(out *outcome) {
	list, _ := r.store.ListEvents(context.Background(), r.session)
	for _, ev := range list {
		var t llm.Telemetry
		if len(ev.Telemetry) > 0 && json.Unmarshal(ev.Telemetry, &t) == nil {
			out.calls++
			out.tokens += int64(t.PromptTokens + t.CompletionTokens)
		}
	}
}

func (r *run) write(name, content string) error {
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func (r *run) read(name string) string {
	raw, _ := os.ReadFile(filepath.Join(r.dir, name))
	return string(raw)
}

func (r *run) exists(name string) bool {
	_, err := os.Stat(filepath.Join(r.dir, name))
	return err == nil
}

// sh runs a command in the task's folder and returns its output.
func (r *run) sh(command string) (string, error) {
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = r.dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// repo turns the task's folder into a Git repository, without the wiki, which is a repository of its own.
func (r *run) repo() error {
	if err := r.write(".gitignore", "wiki/\n.chaski/\n"); err != nil {
		return err
	}
	_, err := r.sh("git init -q && git add -A && git commit -qm start")
	return err
}

// says checks the final answer against a case-insensitive pattern.
func (r *run) says(pattern string) error {
	if !regexp.MustCompile("(?is)" + pattern).MatchString(r.answer) {
		return fmt.Errorf("the answer does not match %q", pattern)
	}
	return nil
}

func need(ok bool, problem string) error {
	if ok {
		return nil
	}
	return errors.New(problem)
}
