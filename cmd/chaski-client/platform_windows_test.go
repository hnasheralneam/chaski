package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsShell(t *testing.T) {
	dir := t.TempDir()
	var output strings.Builder
	cmd := shell(t.Context(), "")
	cmd.Dir = dir
	cmd.Stdout = &output
	if err := runCommand(cmd, "[Console]::Write((Get-Location).Path + ' · café')"); err != nil || output.String() != dir+" · café" {
		t.Fatalf("%q %v", output.String(), err)
	}
	cmd = shell(t.Context(), "")
	if err := runCommand(cmd, "exit 17"); err == nil || cmd.ProcessState.ExitCode() != 17 {
		t.Fatalf("exit status %v", err)
	}
	cmd = shell(t.Context(), "")
	if err := runCommand(cmd, "cmd /c exit 23"); err == nil || cmd.ProcessState.ExitCode() != 23 {
		t.Fatalf("native exit status %v", err)
	}
	cmd = shell(t.Context(), "")
	if err := runCommand(cmd, "Write-Error failure"); err == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Fatalf("non-terminating error status %v", err)
	}
}

func TestWindowsProcessTree(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := shell(ctx, "")
	cmd.Dir = t.TempDir()
	started := make(signalOutput, 1)
	cmd.Stdout = started
	done := make(chan error, 1)
	go func() {
		done <- runCommand(cmd, `$p = Start-Process -FilePath powershell.exe -ArgumentList '-NoProfile -Command Start-Sleep 40' -PassThru; Write-Output $p.Id; Wait-Process -Id $p.Id`)
	}()
	select {
	case pid := <-started:
		cancel()
		if err := <-done; err == nil {
			t.Fatal("command survived cancellation")
		}
		check := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-Command", "if (Get-Process -Id "+strings.TrimSpace(pid)+" -ErrorAction SilentlyContinue) { exit 1 };exit 0")
		if err := check.Run(); err != nil {
			t.Fatalf("child survived: %v", err)
		}
	case err := <-done:
		t.Fatalf("ended early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestWindowsDialog(t *testing.T) {
	// Exercise the real form on the guest agent's non-interactive desktop.
	original := formScript
	defer func() { formScript = original }()
	for _, kind := range []string{"entry", "password", "question", "info"} {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		formScript = strings.Replace(original, "[System.Windows.Forms.Application]::Run($form)", `
 $form.Add_Shown({
    if ($request.kind -eq 'password' -and !$field.UseSystemPasswordChar) { $form.Close();return }
    if ($request.kind -eq 'question' -and $form.AcceptButton.Text -ne 'Cancel') { $form.Close();return }
    $field.Text = 'value'
    $ok.PerformClick()
 })
 [System.Windows.Forms.Application]::Run($form)`, 1)
		out, err := dialog(ctx, kind, "Test & check")
		if err != nil || out != "value" {
			t.Fatalf("%s: %q, %v", kind, out, err)
		}
	}
}
