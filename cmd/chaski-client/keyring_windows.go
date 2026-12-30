//go:build windows

package main

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	keyringPrefix           = "chaski-client/"
)

var (
	advapi32        = windows.NewLazySystemDLL("advapi32.dll")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

type windowsCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func saveToken(_ context.Context, serverURL, token string) {
	if serverURL == "" || token == "" {
		return
	}
	target, err := windows.UTF16PtrFromString(keyringPrefix + serverURL)
	if err != nil {
		return
	}
	user, err := windows.UTF16PtrFromString(serverURL)
	if err != nil {
		return
	}
	blob := []byte(token)
	cred := windowsCredential{
		Type:               credTypeGeneric,
		TargetName:         target,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	_, _, _ = procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
}

func loadToken(_ context.Context, serverURL string) string {
	if serverURL == "" {
		return ""
	}
	target, err := windows.UTF16PtrFromString(keyringPrefix + serverURL)
	if err != nil {
		return ""
	}
	var credPtr *windowsCredential
	r1, _, _ := procCredReadW.Call(
		uintptr(unsafe.Pointer(target)),
		credTypeGeneric,
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 || credPtr == nil {
		return ""
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(credPtr)))
	if credPtr.CredentialBlobSize == 0 || credPtr.CredentialBlob == nil {
		return ""
	}
	blob := unsafe.Slice(credPtr.CredentialBlob, credPtr.CredentialBlobSize)
	return string(blob)
}

func deleteToken(_ context.Context, serverURL string) {
	if serverURL == "" {
		return
	}
	target, err := windows.UTF16PtrFromString(keyringPrefix + serverURL)
	if err != nil {
		return
	}
	_, _, _ = procCredDeleteW.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
}
