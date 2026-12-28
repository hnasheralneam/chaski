package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func browserPath() string {
	for _, browser := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if root := os.Getenv(key); root != "" {
				path := filepath.Join(root, browser)
				if info, err := os.Stat(path); err == nil && !info.IsDir() {
					return path
				}
			}
		}
	}
	return "msedge.exe"
}

func shell(ctx context.Context, script string) *exec.Cmd {
	path := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

//go:embed dialog.ps1
var formScript string

func dialog(ctx context.Context, kind, prompt string) (string, error) {
	cmd := shell(ctx, formScript)
	data, err := json.Marshal(map[string]string{"kind": kind, "prompt": prompt})
	if err != nil {
		return "", err
	}
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	var answer string
	if json.Unmarshal(out, &answer) != nil {
		return "", errors.New("dialog closed")
	}
	return answer, nil
}

// The shell waits for the command on stdin until its entire process tree is
// covered by the job. Closing the job also stops children on unexpected exit.
func runCommand(cmd *exec.Cmd, command string) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	cmd.Args[len(cmd.Args)-1] = `
 $ErrorActionPreference = 'Stop'
 [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
 $line = [Console]::ReadLine()
 if (!$line) { exit 1 }
 $source = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($line))
 $global:LASTEXITCODE = $null
 & ([ScriptBlock]::Create($source))
 $commandSucceeded = $?
 $commandExitCode = $LASTEXITCODE
 if (!$commandSucceeded -or $commandExitCode) { if ($commandExitCode) {exit $commandExitCode}; exit 1 }
 `
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	cmd.Cancel = func() error { return windows.TerminateJobObject(job, 1) }
	if err = cmd.Start(); err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, process)
		windows.CloseHandle(process)
	}
	if err == nil {
		_, err = stdin.Write([]byte(base64.StdEncoding.EncodeToString([]byte(command)) + "\n"))
	}
	stdin.Close()
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	return commandResult(cmd, cmd.Wait())
}
