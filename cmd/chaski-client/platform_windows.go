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
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func browserPath() string {
	for _, browser := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
		for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if root := os.Getenv(key); root != "" {
				path := filepath.Join(root, browser)
				if info, err := os.Stat(path); err == nil && !info.IsDir() {
					return path
				}
			}
		}
	}
	return ""
}

func profileRoot(string) string { return "" }

func missing() string { return "" }

// wsl runs a script in the default WSL distribution. Base64 keeps it clear of Windows' quoting rules.
func wsl(ctx context.Context, script string) *exec.Cmd {
	encoded := base64.StdEncoding.EncodeToString([]byte(script))
	path := filepath.Join(os.Getenv("SystemRoot"), `System32\wsl.exe`)
	return exec.CommandContext(ctx, path, "--exec", "sh", "-c", "f=$(mktemp) && echo "+encoded+" | base64 -d >$f && sh $f; code=$?; rm -f $f; exit $code")
}

// hostScript runs a script where Chaski is installed, which is in WSL.
func hostScript(ctx context.Context, script string) ([]byte, error) {
	cmd := wsl(ctx, script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// keepHostAwake holds WSL open. It stops a distribution, and Chaski in it, soon after the last program from Windows ends.
func keepHostAwake(ctx context.Context) {
	go func() { _, _ = hostScript(ctx, "exec sleep 2147483647") }()
}

// installBlocker says what has to be set up before Chaski can be installed here.
func installBlocker(ctx context.Context) *blocker {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second) // a stopped distribution starts first
	defer cancel()
	out, err := hostScript(ctx, `echo "$WSL_DISTRO_NAME $(uname -r)"`)
	distro, kernel, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if err == nil && distro != "" && !strings.HasPrefix(distro, "docker-desktop") {
		if !strings.HasSuffix(kernel, "-Microsoft") { // the kernel name of WSL 1
			return nil
		}
		return &blocker{Title: "Switch " + distro + " to WSL 2", Link: "https://learn.microsoft.com/windows/wsl/install", Steps: []string{
			"Right-click the Start button and open Terminal.", "Run: wsl --set-version " + distro + " 2", "Come back here and check again.",
		}}
	}
	return &blocker{Title: "Set up Linux on Windows first", Link: "https://learn.microsoft.com/windows/wsl/install", Steps: []string{
		"Right-click the Start button and open Terminal (Admin).", "Run: wsl --install -d Ubuntu", "Restart your computer if Windows asks you to.",
		"Open Ubuntu from the Start menu, and choose a user name and password.", "Open Chaski again, or check again here.",
	}}
}

// runInTerminal runs the script in a window the user sees, since it may ask for a password. The result is its exit code.
func runInTerminal(ctx context.Context, script string) (int, error) {
	cmd := wsl(ctx, "(\n"+script+"\n)\ncode=$?\n"+waitForEnter+"exit $code\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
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
