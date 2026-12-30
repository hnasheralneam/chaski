package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store"
)

// maxChangeNote bounds what a tool's own account of a change to a binary file may take up.
const maxChangeNote = 8 << 10

// FileVersion names the state of a file, so that a page can tell whether what it shows is still current.
func FileVersion(info os.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.ModTime().UnixNano(), info.Size())
}

// runExec runs a command tool. When its spec says which argument names the file it writes, the change is recorded
// like one by write or edit, and can be undone.
func (r *Registry) runExec(ctx context.Context, ec ExecContext, spec config.ToolSpec, args json.RawMessage, env []string) (Output, error) {
	run := func(args json.RawMessage) (string, error) {
		if spec.Panel { // a command that fails must not open the panel
			return RunAction(ctx, ec.Workspace, r.cfg.Workspace.ConfigDir, spec, args, env)
		}
		return RunExecTool(ctx, ec.Workspace, r.cfg.Workspace.ConfigDir, spec, args, env)
	}
	var fields map[string]json.RawMessage
	var path string
	if spec.Shows != "" {
		if err := json.Unmarshal(args, &fields); err != nil {
			return Output{}, fmt.Errorf("invalid arguments: %w", err)
		}
		text, err := RunAction(ctx, ec.Workspace, r.cfg.Workspace.ConfigDir, spec, args, env)
		if err != nil || json.Unmarshal(fields[spec.Shows], &path) != nil || path == "" {
			return Output{Text: text}, err
		}
		return Output{Text: text, Shown: resolvePath(ec.Workspace, path)}, nil
	}
	if spec.Writes == "" {
		return Text(run(args))
	}
	if err := json.Unmarshal(args, &fields); err != nil {
		return Output{}, fmt.Errorf("invalid arguments: %w", err)
	}
	if json.Unmarshal(fields[spec.Writes], &path) != nil || strings.TrimSpace(path) == "" {
		return Output{}, fmt.Errorf("%s is required", spec.Writes)
	}
	full := resolvePath(ec.Workspace, path)
	fields[spec.Writes], _ = json.Marshal(full)
	args, _ = json.Marshal(fields)
	var text string
	change, err := r.trackFile(ctx, full, "", func() (string, error) {
		var err error
		text, err = run(args)
		return text, err
	})
	if change != nil {
		ec.Observer.Record(full, fileModTime(full), change.After)
	}
	return Output{Text: text, Change: change}, err
}

// RunFileAction runs a plugin page's action on the file that the page shows. version, unless empty, is the state of
// the file the page knows; the action does not run on any other.
func (r *Registry) RunFileAction(ctx context.Context, workspace string, spec config.ToolSpec, full, version string, args json.RawMessage, env []string) (string, *FileChange, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return "", nil, fmt.Errorf("invalid arguments: %w", err)
	}
	fields["path"], _ = json.Marshal(full)
	args, _ = json.Marshal(fields)
	run := func() (string, error) {
		return RunAction(ctx, workspace, r.cfg.Workspace.ConfigDir, spec, args, env)
	}
	if spec.Writes == "" {
		text, err := run()
		return text, nil, err
	}
	if spec.Writes != "path" {
		return "", nil, errors.New("a page can only change the file it shows")
	}
	var text string
	change, err := r.trackFile(ctx, full, version, func() (string, error) {
		var err error
		text, err = run()
		return text, err
	})
	if change != nil {
		change.Diff = r.cfg.Redact(change.Diff)
	}
	return text, change, err
}

// trackFile runs something that may write a file, and describes the change if there was one. The old content is saved
// first. A file that is not text has no diff, so the account that run gives of its work stands in for it.
func (r *Registry) trackFile(ctx context.Context, full, version string, run func() (string, error)) (*FileChange, error) {
	defer r.files.lock(full)()
	before, info, err := readRegular(full)
	existed := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if version != "" && (!existed || FileVersion(info) != version) {
		return nil, ErrChangedSince
	}
	change := &FileChange{Path: full}
	if existed {
		if change.Before, err = r.blobs.Put(ctx, before, "application/octet-stream"); err != nil {
			return nil, fmt.Errorf("save the previous version: %w", err)
		}
	}
	note, runErr := run()
	after, _, err := readRegular(full)
	if err != nil {
		return nil, runErr // nothing was written, or it is gone
	}
	if change.After = blobs.Hash(after); change.After == change.Before {
		return nil, runErr
	}
	change.describe(before, after)
	if change.Diff == notText && note != "" {
		change.Diff = store.Truncate(note, maxChangeNote)
	}
	return change, runErr
}
