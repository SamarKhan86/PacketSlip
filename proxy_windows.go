package main

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keyWrite        = 0x20006
	regSZ           = 1
	regDword        = 4

	internetOptionSettingsChanged = 39
	internetOptionRefresh         = 37

	internetSettingsSubkey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
)

var (
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modWininet  = syscall.NewLazyDLL("wininet.dll")

	procRegOpenKeyExW      = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW   = modAdvapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW     = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW    = modAdvapi32.NewProc("RegDeleteValueW")
	procRegCloseKey        = modAdvapi32.NewProc("RegCloseKey")
	procInternetSetOptionW = modWininet.NewProc("InternetSetOptionW")
)

type proxySnapshot struct {
	Active      bool
	Enable      uint32
	HasServer   bool
	Server      string
	HasOverride bool
	Override    string
}

var (
	proxyMu   sync.Mutex
	proxySnap proxySnapshot
)

func regReadDWORD(hKey uintptr, name string) (uint32, bool) {
	var val uint32
	size := uint32(unsafe.Sizeof(val))
	var typ uint32
	r, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16(name))),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&val)),
		uintptr(unsafe.Pointer(&size)),
	)
	return val, r == 0 && typ == regDword
}

func regReadString(hKey uintptr, name string) (string, bool) {
	var size uint32
	var typ uint32
	r, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16(name))),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 || size == 0 {
		return "", false
	}
	buf := make([]uint16, size/2+1)
	r, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16(name))),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 {
		return "", false
	}
	return u16Slice(buf), true
}

func regWriteDWORD(hKey uintptr, name string, val uint32) error {
	r, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16(name))),
		0,
		regDword,
		uintptr(unsafe.Pointer(&val)),
		unsafe.Sizeof(val),
	)
	if r != 0 {
		return fmt.Errorf("RegSetValueExW(%s) failed: %d", name, r)
	}
	return nil
}

func regWriteString(hKey uintptr, name, val string) error {
	u, _ := syscall.UTF16FromString(val)
	r, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(u16(name))),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&u[0])),
		uintptr(len(u)*2),
	)
	if r != 0 {
		return fmt.Errorf("RegSetValueExW(%s) failed: %d", name, r)
	}
	return nil
}

func notifyWinINet() {
	if procInternetSetOptionW.Find() == nil {
		_, _, _ = procInternetSetOptionW.Call(0, internetOptionSettingsChanged, 0, 0)
		_, _, _ = procInternetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
	}
}

func enableSystemProxy(addr string) error {
	proxyMu.Lock()
	defer proxyMu.Unlock()

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(u16(internetSettingsSubkey))),
		0,
		keyRead|keyWrite,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return fmt.Errorf("RegOpenKeyExW failed: %d", r)
	}
	defer procRegCloseKey.Call(hKey)

	if !proxySnap.Active {
		en, _ := regReadDWORD(hKey, "ProxyEnable")
		srv, hasSrv := regReadString(hKey, "ProxyServer")
		ovr, hasOvr := regReadString(hKey, "ProxyOverride")
		proxySnap = proxySnapshot{
			Active:      true,
			Enable:      en,
			HasServer:   hasSrv,
			Server:      srv,
			HasOverride: hasOvr,
			Override:    ovr,
		}
	}

	if err := regWriteString(hKey, "ProxyServer", addr); err != nil {
		return err
	}
	if err := regWriteString(hKey, "ProxyOverride", "<local>"); err != nil {
		return err
	}
	if err := regWriteDWORD(hKey, "ProxyEnable", 1); err != nil {
		return err
	}
	notifyWinINet()
	return nil
}

func restoreSystemProxy() {
	proxyMu.Lock()
	if !proxySnap.Active {
		proxyMu.Unlock()
		return
	}
	snap := proxySnap
	proxySnap = proxySnapshot{}
	proxyMu.Unlock()

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(u16(internetSettingsSubkey))),
		0,
		keyWrite,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return
	}
	defer procRegCloseKey.Call(hKey)

	_ = regWriteDWORD(hKey, "ProxyEnable", snap.Enable)
	if snap.HasServer {
		_ = regWriteString(hKey, "ProxyServer", snap.Server)
	} else {
		_, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(u16("ProxyServer"))))
	}
	if snap.HasOverride {
		_ = regWriteString(hKey, "ProxyOverride", snap.Override)
	} else {
		_, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(u16("ProxyOverride"))))
	}
	notifyWinINet()
}
