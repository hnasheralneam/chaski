//go:build !windows

package main

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	keyringService = "chaski-client"
	keyringTimeout = 5 * time.Second
)

func saveToken(ctx context.Context, serverURL, token string) {
	if serverURL == "" || token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, keyringTimeout)
	defer cancel()
	if runtime.GOOS == "darwin" {
		if strings.ContainsAny(serverURL, "\r\n") || strings.ContainsAny(token, "\r\n") {
			return
		}
		path, err := exec.LookPath("security")
		if err != nil {
			return
		}
		line := "add-generic-password -U -s " + securityQuote(keyringService) +
			" -a " + securityQuote(serverURL) +
			" -w " + securityQuote(token) + "\n"
		cmd := exec.CommandContext(ctx, path, "-i")
		cmd.Stdin = strings.NewReader(line)
		_ = cmd.Run()
		return
	}
	path, err := exec.LookPath("secret-tool")
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, path, "store", "--label=Chaski", "service", keyringService, "url", serverURL)
	cmd.Stdin = strings.NewReader(token)
	_ = cmd.Run()
}

func loadToken(ctx context.Context, serverURL string) string {
	if serverURL == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, keyringTimeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		path, err := exec.LookPath("security")
		if err != nil {
			return ""
		}
		cmd = exec.CommandContext(ctx, path, "find-generic-password", "-s", keyringService, "-a", serverURL, "-w")
	} else {
		path, err := exec.LookPath("secret-tool")
		if err != nil {
			return ""
		}
		cmd = exec.CommandContext(ctx, path, "lookup", "service", keyringService, "url", serverURL)
	}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\r\n")
}

func deleteToken(ctx context.Context, serverURL string) {
	if serverURL == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, keyringTimeout)
	defer cancel()
	if runtime.GOOS == "darwin" {
		path, err := exec.LookPath("security")
		if err != nil {
			return
		}
		_ = exec.CommandContext(ctx, path, "delete-generic-password", "-s", keyringService, "-a", serverURL).Run()
		return
	}
	path, err := exec.LookPath("secret-tool")
	if err != nil {
		return
	}
	_ = exec.CommandContext(ctx, path, "clear", "service", keyringService, "url", serverURL).Run()
}

func securityQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}
