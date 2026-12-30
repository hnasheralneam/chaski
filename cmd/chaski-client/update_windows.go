package main

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func detectLinuxPackageKind() string { return "" }

func applyUpdate(_ context.Context, installerPath, _ string) (applyResult, bool, error) {
	// chaski.iss installs per-user (PrivilegesRequired=lowest) into %LOCALAPPDATA%\Programs\Chaski.
	cmd := exec.Command(installerPath,
		"/VERYSILENT",
		"/SUPPRESSMSGBOXES",
		"/CLOSEAPPLICATIONS",
		"/RESTARTAPPLICATIONS",
		"/CURRENTUSER",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return applyResult{}, false, err
	}
	_ = cmd.Process.Release()
	return applyResult{
		restart: true,
		message: "Installing update and restarting Chaski…",
	}, true, nil
}
