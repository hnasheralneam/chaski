//go:build !linux

package api

func fillPlatformStats(_ *ServerStats, _ string) {}
