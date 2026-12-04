package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	hkeyLocalMachine = 0x80000002
	keyQueryValue    = 0x0001
	keyWow6464Key    = 0x0100
)

var (
	modAdvapi32          = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
)

func readWindowsMachineGuid() string {
	subkey, err := syscall.UTF16PtrFromString(`SOFTWARE\Microsoft\Cryptography`)
	if err != nil {
		return ""
	}
	valName, err := syscall.UTF16PtrFromString("MachineGuid")
	if err != nil {
		return ""
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subkey)),
		0,
		keyQueryValue|keyWow6464Key,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return ""
	}
	defer procRegCloseKey.Call(hKey)

	buf := make([]uint16, 128)
	bufBytes := uint32(len(buf) * 2)
	var valType uint32
	r, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufBytes)),
	)
	if r != 0 || bufBytes == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func windowsDeviceFingerprint() string {
	id := readWindowsMachineGuid()
	if id == "" {
		host, _ := os.Hostname()
		id = "fallback:" + strings.ToLower(strings.TrimSpace(host))
	}
	sum := sha256.Sum256([]byte("packetslip-win-v1:" + strings.ToLower(id)))
	return hex.EncodeToString(sum[:])
}
