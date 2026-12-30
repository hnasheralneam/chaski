package main

import (
	"context"
	"fmt"
	"os"
	"strings"
)

func detectLinuxPackageKind() string { return "" }

func applyUpdate(_ context.Context, installerPath, tempDir string) (applyResult, bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return applyResult{}, false, err
	}
	// Not the caller's context: the script has to outlive this process.
	cmd := shell(context.Background(), windowsUpdateScript(os.Getpid(), installerPath, exe, tempDir))
	if err := cmd.Start(); err != nil {
		return applyResult{}, false, err
	}
	_ = cmd.Process.Release()
	return applyResult{
		restart: true,
		message: "Installing update and restarting Chaski…",
	}, true, nil
}

// windowsUpdateScript waits for Chaski to close, since Windows does not replace a running program,
// installs the update, and opens Chaski again: a silent installer does not do that itself.
// If the installation fails, the old version is opened with an explanation.
func windowsUpdateScript(pid int, installer, app, tempDir string) string {
	return fmt.Sprintf(`
$ErrorActionPreference = 'SilentlyContinue'
Wait-Process -Id %d -Timeout 60
$setup = Start-Process -FilePath %s -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/CLOSEAPPLICATIONS', '/CURRENTUSER' -Wait -PassThru
Start-Process -FilePath %s
Remove-Item -LiteralPath %s -Recurse -Force
if (!$setup -or $setup.ExitCode) {
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show('Chaski could not be updated. You can download the new version from mychaski.dev.', 'Chaski')
}
`, pid, psQuote(installer), psQuote(app), psQuote(tempDir))
}

// psQuote makes one string of s for PowerShell.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
