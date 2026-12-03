package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	winClassName  = "PacketSlipWindowV1"
	winTitle      = "PacketSlip"
	trayTip       = "PacketSlip - double-click to open"
	riotStatusURL = "https://status.riotgames.com/"
	releasesURL   = "https://github.com/ValdikSS/GoodbyeDPI/releases"

	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsVScroll      = 0x00200000
	wsBorder       = 0x00800000
	wsExClientEdge = 0x00000200

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	esMultiline     = 0x0004
	esAutoVScroll   = 0x0040
	esReadOnly      = 0x0800

	emSetSel      = 0x00B1
	emReplaceSel  = 0x00C2
	emScrollCaret = 0x00B7

	wmCreate    = 0x0001
	wmDestroy   = 0x0002
	wmSize      = 0x0005
	wmClose     = 0x0010
	wmQuit      = 0x0012
	wmSetFont   = 0x0030
	wmCommand   = 0x0111
	wmTimer     = 0x0113
	wmLButtonUp = 0x0202
	wmLButtonDb = 0x0203
	wmRButtonUp = 0x0205
	wmAppTray   = 0x8001
	wmAppUI     = 0x8002

	sizeMinimized = 1

	swHide      = 0
	swShow      = 5
	swRestore   = 9
	cwUseDefault = 0x80000000

	colorWindow  = 5
	colorBtnFace = 15

	idcArrow    = 32512
	idiApp      = 32512
	mbOK        = 0x00000000
	mbYesNo     = 0x00000004
	mbIconInfo  = 0x00000040
	mbIconWarn  = 0x00000030
	mbIconError = 0x00000010
	idYes       = 6

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800
	tpmRightBtn = 0x0002
	tpmRetCmd   = 0x0100

	ofnFileMustExist = 0x00001000
	ofnPathMustExist = 0x00000800
	ofnNoChangeDir   = 0x00000008

	timerIDCompat = 1

	idBtnStart  = 101
	idBtnDirect = 102
	idBtnCheck  = 103
	idBtnSave   = 104
	idBtnQuit   = 105
	idEditLog   = 106

	idMenuOpen       = 201
	idMenuHide       = 202
	idMenuStop       = 203
	idMenuPresetRec  = 204
	idMenuPresetAlt  = 205
	idMenuFlushDNS   = 206
	idMenuSelectExe  = 207
	idMenuReleases   = 208
	idMenuRiotStatus = 209
	idMenuQuit       = 210
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modComdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")

	procGetModuleHandleW       = modKernel32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId     = modKernel32.NewProc("GetCurrentThreadId")
	procRegisterClassExW       = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW         = modUser32.NewProc("DefWindowProcW")
	procGetMessageW            = modUser32.NewProc("GetMessageW")
	procTranslateMessage       = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW       = modUser32.NewProc("DispatchMessageW")
	procPostMessageW           = modUser32.NewProc("PostMessageW")
	procSendMessageW           = modUser32.NewProc("SendMessageW")
	procPostQuitMessage        = modUser32.NewProc("PostQuitMessage")
	procDestroyWindow          = modUser32.NewProc("DestroyWindow")
	procShowWindow             = modUser32.NewProc("ShowWindow")
	procSetForegroundWindow    = modUser32.NewProc("SetForegroundWindow")
	procFindWindowW            = modUser32.NewProc("FindWindowW")
	procSetWindowTextW         = modUser32.NewProc("SetWindowTextW")
	procGetWindowTextLengthW   = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW         = modUser32.NewProc("GetWindowTextW")
	procEnableWindow           = modUser32.NewProc("EnableWindow")
	procLoadIconW              = modUser32.NewProc("LoadIconW")
	procLoadCursorW            = modUser32.NewProc("LoadCursorW")
	procMessageBoxW            = modUser32.NewProc("MessageBoxW")
	procCreatePopupMenu        = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW            = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu         = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu            = modUser32.NewProc("DestroyMenu")
	procGetCursorPos           = modUser32.NewProc("GetCursorPos")
	procSetTimer               = modUser32.NewProc("SetTimer")
	procKillTimer              = modUser32.NewProc("KillTimer")
	procRegisterWindowMessageW = modUser32.NewProc("RegisterWindowMessageW")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW    = modShell32.NewProc("ShellExecuteW")
	procIsUserAnAdmin    = modShell32.NewProc("IsUserAnAdmin")

	procGetOpenFileNameW = modComdlg32.NewProc("GetOpenFileNameW")

	procCreateFontW    = modGdi32.NewProc("CreateFontW")
	procGetStockObject = modGdi32.NewProc("GetStockObject")
)

type point struct {
	X int32
	Y int32
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

var (
	appCtx    context.Context
	appCancel context.CancelFunc
	uiThread  uint32

	mainHwnd  uintptr
	hInst     uintptr
	hFont     uintptr
	hFontBold uintptr

	lblStatus uintptr
	btnStart  uintptr
	btnDirect uintptr
	btnCheck  uintptr
	btnSave   uintptr
	btnQuit   uintptr
	editLog   uintptr

	trayAdded    atomic.Bool
	wmTaskbarCrt uint32
	quitting     atomic.Bool
	quitOnce     sync.Once

	uiMu    sync.Mutex
	uiQueue []func()

	busyMu sync.Mutex
	isBusy bool

	presetAlt atomic.Bool

	manualMu     sync.Mutex
	manualExe    string
	manualHashes map[string]string

	engineMu     sync.Mutex
	engineCmd    *exec.Cmd
	engineJob    *processJob
	engineDone   chan struct{}
	engineRunDir string
	engineLogF   *os.File
)

func init() {
	appCtx, appCancel = context.WithCancel(context.Background())
}

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func u16Slice(buf []uint16) string {
	return syscall.UTF16ToString(buf)
}

func currentThreadID() uint32 {
	r, _, _ := procGetCurrentThreadId.Call()
	return uint32(r)
}

func isAdmin() bool {
	r, _, _ := procIsUserAnAdmin.Call()
	return r != 0
}

func ui(fn func()) {
	if fn == nil || quitting.Load() {
		return
	}
	if currentThreadID() == uiThread && mainHwnd != 0 {
		fn()
		return
	}
	uiMu.Lock()
	hwnd := mainHwnd
	if hwnd == 0 || quitting.Load() {
		uiMu.Unlock()
		return
	}
	uiQueue = append(uiQueue, fn)
	uiMu.Unlock()
	_, _, _ = procPostMessageW.Call(hwnd, wmAppUI, 0, 0)
}

func drainUI() {
	for {
		uiMu.Lock()
		if len(uiQueue) == 0 {
			uiMu.Unlock()
			return
		}
		batch := uiQueue
		uiQueue = nil
		uiMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

func set(hwnd uintptr, text string) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16(text))))
}

func enable(hwnd uintptr, on bool) {
	if hwnd == 0 {
		return
	}
	var b uintptr
	if on {
		b = 1
	}
	_, _, _ = procEnableWindow.Call(hwnd, b)
}

func appendLog(text string) {
	if editLog == 0 || quitting.Load() {
		return
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\r\n"
	} else {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	}
	n, _, _ := procGetWindowTextLengthW.Call(editLog)
	_, _, _ = procSendMessageW.Call(editLog, emSetSel, n, n)
	_, _, _ = procSendMessageW.Call(editLog, emReplaceSel, 0, uintptr(unsafe.Pointer(u16(text))))
	_, _, _ = procSendMessageW.Call(editLog, emScrollCaret, 0, 0)
}

func logLine(s string) {
	ui(func() {
		appendLog(s)
	})
}

func alert(text string) {
	_, _, _ = procMessageBoxW.Call(mainHwnd, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(winTitle))), mbOK|mbIconInfo)
}

func confirm(text string) bool {
	r, _, _ := procMessageBoxW.Call(mainHwnd, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(winTitle))), mbYesNo|mbIconWarn)
	return r == idYes
}

func show() {
	if mainHwnd == 0 {
		return
	}
	_, _, _ = procShowWindow.Call(mainHwnd, swRestore)
	_, _, _ = procShowWindow.Call(mainHwnd, swShow)
	_, _, _ = procSetForegroundWindow.Call(mainHwnd)
}

func hide() {
	if mainHwnd == 0 {
		return
	}
	_, _, _ = procShowWindow.Call(mainHwnd, swHide)
}

func trayAdd() {
	if mainHwnd == 0 || quitting.Load() {
		return
	}
	hIcon, _, _ := procLoadIconW.Call(0, idiApp)
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = mainHwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmAppTray
	nid.HIcon = hIcon
	tip, _ := syscall.UTF16FromString(trayTip)
	copy(nid.SzTip[:], tip)

	r, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r != 0 {
		trayAdded.Store(true)
	}
}

func trayDelete() {
	if !trayAdded.Swap(false) || mainHwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = mainHwnd
	nid.UID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func running() bool {
	engineMu.Lock()
	defer engineMu.Unlock()
	return engineCmd != nil
}

func refresh() {
	if lblStatus == 0 || quitting.Load() {
		return
	}
	busyMu.Lock()
	busy := isBusy
	busyMu.Unlock()

	eng := running()
	if eng {
		set(btnStart, "Stop website access")
	} else {
		set(btnStart, "Start website access")
	}

	enable(btnStart, !busy)
	enable(btnDirect, !busy)
	enable(btnCheck, !busy)
	enable(btnSave, true)
	enable(btnQuit, true)
}

func job(statusText string, work func(context.Context) (string, string, error)) {
	busyMu.Lock()
	if isBusy || quitting.Load() {
		busyMu.Unlock()
		return
	}
	isBusy = true
	busyMu.Unlock()

	if statusText != "" {
		set(lblStatus, statusText)
	}
	refresh()

	go func() {
		newStatus, detail, err := work(appCtx)
		if quitting.Load() {
			return
		}
		ui(func() {
			busyMu.Lock()
			isBusy = false
			busyMu.Unlock()

			if err != nil {
				if !errors.Is(err, context.Canceled) {
					appendLog("ERROR: " + err.Error())
					set(lblStatus, "OFF - "+err.Error())
				}
			} else {
				if detail != "" {
					appendLog(detail)
				}
				if newStatus != "" {
					set(lblStatus, newStatus)
				} else if running() {
					set(lblStatus, "RUNNING - website engine active")
				} else {
					set(lblStatus, "OFF - website engine stopped")
				}
			}
			refresh()
		})
	}()
}

func command(ctx context.Context, exe string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	resolved := exe
	if !filepath.IsAbs(exe) {
		if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
			cand := filepath.Join(sysRoot, "System32", exe)
			if _, err := os.Stat(cand); err == nil {
				resolved = cand
			} else if strings.EqualFold(exe, "powershell.exe") {
				ps := filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
				if _, err := os.Stat(ps); err == nil {
					resolved = ps
				}
			}
		}
	}

	cmd := exec.CommandContext(cctx, resolved, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s failed: %w", filepath.Base(exe), err)
	}
	return string(out), nil
}

func names(ctx context.Context) (map[string]bool, error) {
	out, err := command(ctx, "tasklist.exe", "/FO", "CSV", "/NH")
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(out))
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	res := make(map[string]bool, len(rows))
	for _, row := range rows {
		if len(row) > 0 {
			name := strings.ToLower(strings.TrimSpace(row[0]))
			if name != "" {
				res[name] = true
			}
		}
	}
	if len(res) == 0 {
		return nil, errors.New("no usable process records")
	}
	return res, nil
}

func warpStatus(ctx context.Context) string {
	progFiles := os.Getenv("ProgramFiles")
	if progFiles == "" {
		progFiles = `C:\Program Files`
	}
	warpCLI := filepath.Join(progFiles, "Cloudflare", "Cloudflare WARP", "warp-cli.exe")
	if _, err := os.Stat(warpCLI); err != nil {
		return "WARP CLI not found"
	}
	out, err := command(ctx, warpCLI, "status")
	if err != nil {
		return "WARP status unavailable"
	}
	return strings.TrimSpace(out)
}

func warpStatusIncompatible(status string) (string, string) {
	st := strings.ToLower(strings.TrimSpace(status))
	if strings.Contains(st, "disconnected") && !strings.Contains(st, "connected to") && !strings.Contains(st, "connecting") {
		return "", ""
	}
	if strings.Contains(st, "connecting") || strings.Contains(st, "connected to") || strings.Contains(st, "status update: connected") {
		return "Cloudflare WARP", "WARP tunnel active"
	}
	return "WARP (active or status unknown)", strings.TrimSpace(status)
}

func incompatible(ctx context.Context, procs map[string]bool) (string, string) {
	riotProcs := []string{
		"valorant.exe",
		"valorant-win64-shipping.exe",
		"riotclientservices.exe",
		"riotclientux.exe",
		"riotclientuxrender.exe",
	}
	for _, p := range riotProcs {
		if procs[p] {
			return "Riot/VALORANT client", p + " detected"
		}
	}
	if procs["warp-svc.exe"] || procs["cloudflare warp.exe"] || procs["warp-cli.exe"] {
		return warpStatusIncompatible(warpStatus(ctx))
	}
	return "", ""
}

func directDiagnostics(ctx context.Context) string {
	var sb strings.Builder
	sb.WriteString("Direct diagnostics (no packet changes).\r\n")

	if procs, err := names(ctx); err != nil {
		sb.WriteString("Process check unavailable.\r\n")
	} else {
		if bad, why := incompatible(ctx, procs); bad != "" {
			sb.WriteString(fmt.Sprintf("%s detected (%s).\r\n", bad, why))
		}
		if procs["goodbyedpi.exe"] {
			sb.WriteString("Another GoodbyeDPI process is running. Close it separately.\r\n")
		}
	}

	if out, err := command(ctx, "sc.exe", "query", "vgc"); err != nil {
		sb.WriteString("Vanguard service status unavailable.\r\n")
	} else {
		sb.WriteString("Vanguard service (read only): " + strings.TrimSpace(strings.ReplaceAll(out, "\r\n", " ")) + "\r\n")
	}

	sb.WriteString("WARP: " + warpStatus(ctx) + "\r\n")

	psCmd := "Get-CimInstance Win32_SystemDriver -ErrorAction Stop | Where-Object { $_.Name -like '*WinDivert*' -or $_.PathName -like '*WinDivert*' } | Select-Object Name,State | ConvertTo-Json -Compress"
	if out, err := command(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", psCmd); err != nil {
		sb.WriteString("WinDivert inventory unavailable.\r\n")
	} else if trimmed := strings.TrimSpace(out); trimmed == "" {
		sb.WriteString("No WinDivert driver reported.\r\n")
	} else {
		sb.WriteString("WinDivert inventory: " + trimmed + "\r\n")
	}

	results := checkAccess(ctx)
	_, _, summary := accessSummary(results)
	sb.WriteString(summary)

	sp := speedCheck(ctx)
	sb.WriteString("Direct speed: " + sp.String() + "\r\n")
	sb.WriteString("If VALORANT fails to launch, check the Riot/VAN error and restart Windows after using the old engine. If WARP cannot connect, check its client error; blocked tunnel ports need network administrator approval. HTTPS success does not verify game UDP.\r\n")
	return sb.String()
}

func choose() {
	if !isAdmin() {
		alert("Manual engine selection requires an administrator instance. Automatic setup uses the pinned official release.")
		return
	}
	buf := make([]uint16, 1024)
	filter := "goodbyedpi.exe\x00goodbyedpi.exe\x00Executable (*.exe)\x00*.exe\x00\x00"
	filterU16, _ := syscall.UTF16FromString(filter)

	var ofn openFileNameW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = mainHwnd
	ofn.LpstrFilter = &filterU16[0]
	ofn.LpstrFile = &buf[0]
	ofn.NMaxFile = uint32(len(buf))
	ofn.LpstrTitle = u16("Select official goodbyedpi.exe")
	ofn.Flags = ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir

	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return
	}
	selected := u16Slice(buf)
	hashes, err := snapshot(selected)
	if err != nil {
		alert(err.Error())
		return
	}

	var sb strings.Builder
	sb.WriteString("Local fingerprints (not proof of authenticity):\r\n")
	for k, v := range hashes {
		sb.WriteString(fmt.Sprintf("%s: %s\r\n", k, v))
	}
	sb.WriteString("\r\nOnly trust the official GoodbyeDPI release. Approve these local fingerprints?")
	if !confirm(sb.String()) {
		return
	}

	manualMu.Lock()
	manualExe = selected
	manualHashes = hashes
	manualMu.Unlock()

	appendLog("Selected manual engine: " + selected)
}

func begin(ctx context.Context, exePath string, args []string, runDir string) error {
	engineMu.Lock()
	defer engineMu.Unlock()

	if engineCmd != nil {
		return errors.New("already running")
	}

	if procs, err := names(ctx); err == nil {
		if bad, why := incompatible(ctx, procs); bad != "" {
			return fmt.Errorf("%s is active; use direct mode (%s)", bad, why)
		}
		if procs["goodbyedpi.exe"] {
			return errors.New("another GoodbyeDPI is running")
		}
	}

	manualMu.Lock()
	mExe := manualExe
	mHashes := manualHashes
	manualMu.Unlock()

	if mExe != "" && strings.EqualFold(mExe, exePath) {
		cur, err := snapshot(exePath)
		if err != nil || !reflect.DeepEqual(cur, mHashes) {
			return errors.New("engine files changed; select again")
		}
	}

	logPath := filepath.Join(appDataDir(), "engine.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	jobObj, _ := createKillOnCloseJob()

	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}

	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		if jobObj != nil {
			jobObj.terminateAndClose()
		}
		return err
	}

	if jobObj != nil && cmd.Process != nil {
		_ = jobObj.assignPID(cmd.Process.Pid)
	}

	done := make(chan struct{})
	engineCmd = cmd
	engineJob = jobObj
	engineDone = done
	engineRunDir = runDir
	engineLogF = lf

	go func(c *exec.Cmd, j *processJob, d chan struct{}, dir string, logFile *os.File) {
		_ = c.Wait()
		_ = logFile.Close()
		if j != nil {
			j.terminateAndClose()
		}
		if dir != "" {
			_ = os.RemoveAll(dir)
		}

		engineMu.Lock()
		if engineCmd == c {
			engineCmd = nil
			engineJob = nil
			engineDone = nil
			engineRunDir = ""
			engineLogF = nil
		}
		engineMu.Unlock()

		close(d)

		if !quitting.Load() {
			ui(func() {
				appendLog("Website engine exited.")
				set(lblStatus, "OFF - engine exited")
				refresh()
			})
		}
	}(cmd, jobObj, done, runDir, lf)

	return nil
}

func stop() error {
	return stopEngine(true)
}

func stopEngine(stopDriver bool) error {
	engineMu.Lock()
	cmd := engineCmd
	jobObj := engineJob
	done := engineDone
	runDir := engineRunDir
	lf := engineLogF
	engineMu.Unlock()

	if cmd == nil {
		return errors.New("No owned engine running.")
	}

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
		_ = cmd.Process.Signal(os.Interrupt)
	}

	if done != nil {
		select {
		case <-done:
			return nil
		case <-time.After(750 * time.Millisecond):
		}
	}

	if jobObj != nil {
		jobObj.terminateAndClose()
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if pid > 0 {
		killProcessTree(pid)
	}
	if stopDriver && isAdmin() {
		stopWinDivertDriverBestEffort()
	}

	if done != nil {
		select {
		case <-done:
		case <-time.After(1200 * time.Millisecond):
		}
	}

	if lf != nil {
		_ = lf.Close()
	}
	if runDir != "" {
		_ = os.RemoveAll(runDir)
	}

	engineMu.Lock()
	if engineCmd == cmd {
		engineCmd = nil
		engineJob = nil
		engineDone = nil
		engineRunDir = ""
		engineLogF = nil
	}
	engineMu.Unlock()

	return nil
}

func stopOnlyEngine() {
	if running() {
		_ = stopEngine(false)
	}
}

func stopForce() {
	if running() {
		_ = stopEngine(true)
	}
}

func quit() {
	quitOnce.Do(func() {
		quitting.Store(true)
		appCancel()

		// Failsafe: never hang even if a driver, pipe, or Win32 call stalls.
		time.AfterFunc(2500*time.Millisecond, func() {
			os.Exit(0)
		})

		if mainHwnd != 0 {
			_, _, _ = procKillTimer.Call(mainHwnd, timerIDCompat)
		}
		trayDelete()
		stopForce()

		if currentThreadID() == uiThread && mainHwnd != 0 {
			_, _, _ = procDestroyWindow.Call(mainHwnd)
			_, _, _ = procPostQuitMessage.Call(0)
		} else if mainHwnd != 0 {
			_, _, _ = procPostMessageW.Call(mainHwnd, wmClose, 0, 0)
		}
	})
}

func openURL(url string) {
	_, _, _ = procShellExecuteW.Call(mainHwnd, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(url))), 0, 0, swShow)
}

func action(id int) {
	switch id {
	case idBtnStart:
		if running() {
			job("Stopping...", func(ctx context.Context) (string, string, error) {
				if err := stop(); err != nil {
					return "", "", err
				}
				return "OFF - website engine stopped", "Owned engine stopped. Driver may remain loaded; reboot before gaming if needed.", nil
			})
			return
		}
		if !isAdmin() {
			exe, err := os.Executable()
			if err != nil {
				alert(err.Error())
				return
			}
			args := "--start"
			if presetAlt.Load() {
				args += " --alternate"
			}
			r, _, _ := procShellExecuteW.Call(
				mainHwnd,
				uintptr(unsafe.Pointer(u16("runas"))),
				uintptr(unsafe.Pointer(u16(exe))),
				uintptr(unsafe.Pointer(u16(args))),
				0,
				swShow,
			)
			if r <= 32 {
				appendLog("Administrator permission was not granted. Nothing started.")
				return
			}
			quit()
			return
		}

		alt := presetAlt.Load()
		job("Testing website access...", func(ctx context.Context) (string, string, error) {
			appendLogLine := "Checking Steam, Discord, Riot and other HTTPS endpoints; trying verified engine if needed..."
			logLine(appendLogLine)
			preset, status, err := autoAccess(ctx, alt)
			if err != nil {
				return "", "", err
			}
			if preset == "direct" {
				return status, status, nil
			}
			return status, "Active (" + preset + "): " + status, nil
		})

	case idBtnDirect:
		job("Switching to direct network for games and WARP...", func(ctx context.Context) (string, string, error) {
			stopForce()
			diag := directDiagnostics(ctx)
			return "Direct - website engine off", diag, nil
		})

	case idBtnCheck:
		job("Testing connectivity...", func(ctx context.Context) (string, string, error) {
			results := checkAccess(ctx)
			okCount, _, summary := accessSummary(results)
			if running() {
				return fmt.Sprintf("RUNNING - %d/%d HTTPS OK (native apps unverified)", okCount, len(results)), summary, nil
			}
			return fmt.Sprintf("OFF - %d/%d HTTPS OK", okCount, len(results)), summary, nil
		})

	case idBtnSave:
		n, _, _ := procGetWindowTextLengthW.Call(editLog)
		buf := make([]uint16, n+2)
		_, _, _ = procGetWindowTextW.Call(editLog, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		reportPath := filepath.Join(appDataDir(), "report.txt")
		if err := os.WriteFile(reportPath, []byte(u16Slice(buf)), 0o644); err != nil {
			alert(err.Error())
			return
		}
		appendLog("Report saved: " + reportPath)
		alert("Report saved:\n" + reportPath)

	case idBtnQuit, idMenuQuit:
		quit()

	case idMenuOpen:
		show()

	case idMenuHide:
		hide()

	case idMenuStop:
		if running() {
			job("Stopping...", func(ctx context.Context) (string, string, error) {
				if err := stop(); err != nil {
					return "", "", err
				}
				return "OFF - website engine stopped", "Owned engine stopped. Driver may remain loaded; reboot before gaming if needed.", nil
			})
		}

	case idMenuPresetRec:
		presetAlt.Store(false)
		appendLog("Keeping preset: Recommended (-9)")

	case idMenuPresetAlt:
		presetAlt.Store(true)
		appendLog("Keeping preset: Alternate (-5)")

	case idMenuFlushDNS:
		if confirm("Flush Windows DNS resolver cache?") {
			job("Flushing DNS...", func(ctx context.Context) (string, string, error) {
				out, err := command(ctx, "ipconfig.exe", "/flushdns")
				if err != nil {
					return "", "", err
				}
				return "", strings.TrimSpace(out), nil
			})
		}

	case idMenuSelectExe:
		choose()

	case idMenuReleases:
		openURL(releasesURL)

	case idMenuRiotStatus:
		openURL(riotStatusURL)
	}
}

func menu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuOpen, uintptr(unsafe.Pointer(u16("Open PacketSlip"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuHide, uintptr(unsafe.Pointer(u16("Hide to tray"))))
	if running() {
		_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuStop, uintptr(unsafe.Pointer(u16("Stop website engine"))))
	}
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)

	recFlags := uintptr(mfString)
	altFlags := uintptr(mfString)
	if presetAlt.Load() {
		altFlags |= mfChecked
	} else {
		recFlags |= mfChecked
	}
	_, _, _ = procAppendMenuW.Call(hMenu, recFlags, idMenuPresetRec, uintptr(unsafe.Pointer(u16("Preset: Recommended (-9)"))))
	_, _, _ = procAppendMenuW.Call(hMenu, altFlags, idMenuPresetAlt, uintptr(unsafe.Pointer(u16("Preset: Alternate (-5)"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuFlushDNS, uintptr(unsafe.Pointer(u16("Flush DNS cache"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuSelectExe, uintptr(unsafe.Pointer(u16("Select official goodbyedpi.exe"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuReleases, uintptr(unsafe.Pointer(u16("Open official releases"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuRiotStatus, uintptr(unsafe.Pointer(u16("Riot status"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuQuit, uintptr(unsafe.Pointer(u16("Quit PacketSlip"))))

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(mainHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmRightBtn|tpmRetCmd, uintptr(pt.X), uintptr(pt.Y), 0, mainHwnd, 0)
	if cmd != 0 {
		action(int(cmd))
	}
}

func wnd(hwnd, msg, wParam, lParam uintptr) uintptr {
	m := uint32(msg)
	if wmTaskbarCrt != 0 && m == wmTaskbarCrt {
		trayAdd()
		return 0
	}

	switch m {
	case wmAppUI:
		drainUI()
		return 0

	case wmAppTray:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDb:
			show()
		case wmRButtonUp:
			menu()
		}
		return 0

	case wmCommand:
		id := int(wParam & 0xFFFF)
		action(id)
		return 0

	case wmTimer:
		if wParam == timerIDCompat && running() {
			go func() {
				procs, err := names(appCtx)
				if err != nil {
					return
				}
				if bad, _ := incompatible(appCtx, procs); bad != "" {
					stopForce()
					ui(func() {
						appendLog("Compatibility guard stopped engine (" + bad + " detected).")
						set(lblStatus, "Direct - compatibility guard stopped engine")
						refresh()
					})
				}
			}()
		}
		return 0

	case wmSize:
		if wParam == sizeMinimized && trayAdded.Load() {
			hide()
			return 0
		}

	case wmClose:
		quit()
		return 0

	case wmDestroy:
		trayDelete()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func child(className, text string, style, exStyle uint32, x, y, w, h int32, id uintptr, font uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(u16(className))),
		uintptr(unsafe.Pointer(u16(text))),
		uintptr(wsChild|wsVisible|style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		mainHwnd, id, hInst, 0,
	)
	if hwnd != 0 && font != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetFont, font, 1)
	}
	return hwnd
}

func main() {
	runtime.LockOSThread()
	uiThread = currentThreadID()

	startImmediately := false
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--start":
			startImmediately = true
		case "--alternate":
			presetAlt.Store(true)
		}
	}

	if !startImmediately {
		existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(u16(winClassName))), 0)
		if existing != 0 {
			_, _, _ = procShowWindow.Call(existing, swRestore)
			_, _, _ = procShowWindow.Call(existing, swShow)
			_, _, _ = procSetForegroundWindow.Call(existing)
			return
		}
	}

	_ = appDataDir()
	hInst, _, _ = procGetModuleHandleW.Call(0)
	hIcon, _, _ := procLoadIconW.Call(0, idiApp)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	wmMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	wmTaskbarCrt = uint32(wmMsg)

	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(wnd)
	wc.HInstance = hInst
	wc.HIcon = hIcon
	wc.HCursor = hCursor
	wc.HbrBackground = colorWindow + 1
	wc.LpszClassName = u16(winClassName)
	wc.HIconSm = hIcon

	if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		alert("Could not register window")
		return
	}

	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible)
	mainHwnd, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16(winClassName))),
		uintptr(unsafe.Pointer(u16(winTitle))),
		uintptr(style),
		cwUseDefault, cwUseDefault, 500, 485,
		0, 0, hInst, 0,
	)
	if mainHwnd == 0 {
		alert("Could not create window")
		return
	}

	hFont, _, _ = procCreateFontW.Call(
		uintptr(^uint32(15)+1), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(u16("Segoe UI"))),
	)
	hFontBold, _, _ = procCreateFontW.Call(
		uintptr(^uint32(25)+1), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(u16("Segoe UI"))),
	)
	if hFont == 0 {
		hFont, _, _ = procGetStockObject.Call(17)
	}
	if hFontBold == 0 {
		hFontBold = hFont
	}

	child("STATIC", winTitle, 0, 0, 16, 12, 452, 34, 0, hFontBold)
	child("STATIC", "Steam  /  Discord  /  Riot  /  WARP", 0, 0, 16, 50, 452, 22, 0, hFont)
	lblStatus = child("STATIC", "Direct - no network changes", 0, 0, 16, 76, 452, 22, 0, hFont)

	btnStart = child("BUTTON", "Start website access", bsDefPushButton|wsTabStop, 0, 16, 108, 452, 38, idBtnStart, hFont)
	btnDirect = child("BUTTON", "Game / WARP (direct)", bsPushButton|wsTabStop, 0, 16, 154, 452, 36, idBtnDirect, hFont)
	child("STATIC", "Website access only. Direct mode stops the packet engine.", 0, 0, 16, 200, 452, 22, 0, hFont)

	editLog = child("EDIT", "", esMultiline|esAutoVScroll|esReadOnly|wsVScroll|wsBorder, wsExClientEdge, 16, 228, 452, 134, idEditLog, hFont)

	btnCheck = child("BUTTON", "Check connection", bsPushButton|wsTabStop, 0, 16, 372, 144, 32, idBtnCheck, hFont)
	btnSave = child("BUTTON", "Save report", bsPushButton|wsTabStop, 0, 170, 372, 144, 32, idBtnSave, hFont)
	btnQuit = child("BUTTON", "Quit", bsPushButton|wsTabStop, 0, 324, 372, 144, 32, idBtnQuit, hFont)
	child("STATIC", "Minimize to keep in tray. Close or Quit stops the engine.", 0, 0, 16, 414, 452, 22, 0, hFont)

	trayAdd()
	if !trayAdded.Load() {
		appendLog("Tray registration failed; minimize will stay on taskbar.")
	}

	appendLog("Ready. Start for website checks, or Game / WARP for direct diagnostics. Use only on authorized networks. No changes to Vanguard or WARP settings.")
	refresh()

	_, _, _ = procSetTimer.Call(mainHwnd, timerIDCompat, 3000, 0)

	if startImmediately {
		action(idBtnStart)
	}

	var m msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	appCancel()
	trayDelete()
	stopForce()
	os.Exit(0)
}
