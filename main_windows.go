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
	bsOwnerDraw     = 0x0000000B
	esMultiline     = 0x0004
	esAutoVScroll   = 0x0040
	esReadOnly      = 0x0800

	emSetSel      = 0x00B1
	emReplaceSel  = 0x00C2
	emScrollCaret = 0x00B7

	wmCreate         = 0x0001
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmQuit           = 0x0012
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorStatic = 0x0138
	wmLButtonUp      = 0x0202
	wmLButtonDb      = 0x0203
	wmRButtonUp      = 0x0205
	wmAppTray        = 0x8001
	wmAppUI          = 0x8002

	odsSelected = 0x0001
	odsDisabled = 0x0004

	dtCenter     = 0x0001
	dtVCenter    = 0x0004
	dtSingleLine = 0x0020

	transparentBk = 1
	opaqueBk      = 2

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwaCaptionColor           = 35
	dwmwcpRound                 = 2

	colBg      = 0x001B1613 // #13161B
	colSurface = 0x0028201B // #1B2028
	colBorder  = 0x0040332B // #2B3340
	colText    = 0x00FAF6F3 // #F3F6FA
	colMuted   = 0x00B8A394 // #94A3B8
	colLogText = 0x00EEE4DC // #DCE4EE
	colBlue    = 0x00EB6325 // #2563EB
	colBluePr  = 0x00D84E1D // #1D4ED8
	colBlueDis = 0x005F3A1E // #1E3A5F
	colRed     = 0x002626DC // #DC2626
	colRedPr   = 0x001C1CB9 // #B91C1C
	colSecBg   = 0x00352A23 // #232A35
	colSecPr   = 0x0029201A // #1A2029
	colSecBdr  = 0x00554133 // #334155
	colSecDis  = 0x00251F1A // #1A1F25
	colQuitBg  = 0x00211D2B // #2B1D21
	colQuitPr  = 0x0029223D // #3D2229
	colQuitBdr = 0x00352B5C // #5C2B35
	colQuitTxt = 0x00A5A5FC // #FCA5A5
	colDotOk   = 0x005EC522 // #22C55E
	colDotWarn = 0x000B9EF5 // #F59E0B
	colDotErr  = 0x004444EF // #EF4444
	colDotIdle = 0x008B7464 // #64748B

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

	timerIDCompat    = 1
	timerIDWarpCheck = 2

	idBtnStart    = 101
	idBtnDirect   = 102
	idBtnCheck    = 103
	idBtnSave     = 104
	idBtnQuit     = 105
	idEditLog     = 106
	idBtnModeFull = 107
	idBtnModeSafe = 108
	idBtnRescan   = 109
	idBtnWarpCfg  = 110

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
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	modUxtheme  = syscall.NewLazyDLL("uxtheme.dll")

	procGetModuleHandleW          = modKernel32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId        = modKernel32.NewProc("GetCurrentThreadId")
	procRegisterClassExW          = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW           = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW            = modUser32.NewProc("DefWindowProcW")
	procGetMessageW               = modUser32.NewProc("GetMessageW")
	procTranslateMessage          = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW          = modUser32.NewProc("DispatchMessageW")
	procPostMessageW              = modUser32.NewProc("PostMessageW")
	procSendMessageW              = modUser32.NewProc("SendMessageW")
	procPostQuitMessage           = modUser32.NewProc("PostQuitMessage")
	procDestroyWindow             = modUser32.NewProc("DestroyWindow")
	procShowWindow                = modUser32.NewProc("ShowWindow")
	procSetForegroundWindow       = modUser32.NewProc("SetForegroundWindow")
	procFindWindowW               = modUser32.NewProc("FindWindowW")
	procSetWindowTextW            = modUser32.NewProc("SetWindowTextW")
	procGetWindowTextLengthW      = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW            = modUser32.NewProc("GetWindowTextW")
	procEnableWindow              = modUser32.NewProc("EnableWindow")
	procLoadIconW                 = modUser32.NewProc("LoadIconW")
	procLoadCursorW               = modUser32.NewProc("LoadCursorW")
	procMessageBoxW               = modUser32.NewProc("MessageBoxW")
	procCreatePopupMenu           = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW               = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu            = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu               = modUser32.NewProc("DestroyMenu")
	procGetCursorPos              = modUser32.NewProc("GetCursorPos")
	procSetTimer                  = modUser32.NewProc("SetTimer")
	procKillTimer                 = modUser32.NewProc("KillTimer")
	procRegisterWindowMessageW    = modUser32.NewProc("RegisterWindowMessageW")
	procBeginPaint                = modUser32.NewProc("BeginPaint")
	procEndPaint                  = modUser32.NewProc("EndPaint")
	procFillRect                  = modUser32.NewProc("FillRect")
	procDrawTextW                 = modUser32.NewProc("DrawTextW")
	procInvalidateRect            = modUser32.NewProc("InvalidateRect")
	procGetClientRect             = modUser32.NewProc("GetClientRect")
	procSetProcessDPIAware        = modUser32.NewProc("SetProcessDPIAware")
	procSetProcessDpiAwarenessCtx = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem           = modUser32.NewProc("GetDpiForSystem")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW    = modShell32.NewProc("ShellExecuteW")
	procIsUserAnAdmin    = modShell32.NewProc("IsUserAnAdmin")

	procGetOpenFileNameW = modComdlg32.NewProc("GetOpenFileNameW")

	procCreateFontW      = modGdi32.NewProc("CreateFontW")
	procGetStockObject   = modGdi32.NewProc("GetStockObject")
	procCreateSolidBrush = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen        = modGdi32.NewProc("CreatePen")
	procSelectObject     = modGdi32.NewProc("SelectObject")
	procDeleteObject     = modGdi32.NewProc("DeleteObject")
	procSetTextColor     = modGdi32.NewProc("SetTextColor")
	procSetBkColor       = modGdi32.NewProc("SetBkColor")
	procSetBkMode        = modGdi32.NewProc("SetBkMode")
	procRoundRect        = modGdi32.NewProc("RoundRect")
	procEllipse          = modGdi32.NewProc("Ellipse")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
	procSetWindowTheme        = modUxtheme.NewProc("SetWindowTheme")
)

type point struct {
	X int32
	Y int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	Hdc        uintptr
	RcItem     rect
	ItemData   uintptr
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
	hFontBtn  uintptr
	hFontMono uintptr

	brushBg      uintptr
	brushSurface uintptr
	penBorder    uintptr
	dpi          int32 = 96
	statusStr          = "Direct - no network changes"

	lblTitle    uintptr
	lblSub      uintptr
	lblStatus   uintptr
	lblInfo     uintptr
	lblFooter   uintptr
	btnModeFull uintptr
	btnModeSafe uintptr
	btnStart    uintptr
	btnDirect   uintptr
	btnWarpCfg  uintptr
	btnCheck    uintptr
	btnRescan   uintptr
	btnSave     uintptr
	btnQuit     uintptr
	editLog     uintptr
	logCardRect rect
	dotRect     rect

	trayAdded    atomic.Bool
	wmTaskbarCrt uint32
	quitting     atomic.Bool
	quitOnce     sync.Once

	uiMu    sync.Mutex
	uiQueue []func()

	busyMu sync.Mutex
	isBusy bool

	presetAlt   atomic.Bool
	modeMu      sync.Mutex
	currentMode = modeFull
	activeMode  = modeFull

	manualMu     sync.Mutex
	manualExe    string
	manualHashes map[string]string

	engineMu     sync.Mutex
	engineCmd    *exec.Cmd
	engineJob    *processJob
	engineDone   chan struct{}
	engineRunDir string
	engineLogF   *os.File

	warpWatchMu   sync.Mutex
	warpCheckBusy bool
	warpFailCount int
	warpAlertedEP string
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

func dp(px int32) int32 {
	if dpi <= 0 {
		return px
	}
	return (px * dpi) / 96
}

func set(hwnd uintptr, text string) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16(text))))
	if hwnd == lblStatus {
		statusStr = text
		_, _, _ = procInvalidateRect.Call(mainHwnd, 0, 1)
	} else {
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
	}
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
	_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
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

func jobBusy() bool {
	busyMu.Lock()
	defer busyMu.Unlock()
	return isBusy
}

func setStatus(s string) {
	ui(func() {
		set(lblStatus, s)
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

func getMode() string {
	modeMu.Lock()
	defer modeMu.Unlock()
	return currentMode
}

func setMode(mode string) {
	if mode != modeDriverless {
		mode = modeFull
	}
	modeMu.Lock()
	currentMode = mode
	modeMu.Unlock()

	cfg := loadConfig()
	cfg.LastMode = mode
	_ = saveConfig(cfg)

	if lblInfo != 0 {
		if mode == modeDriverless {
			set(lblInfo, "Vanguard-Safe: driverless local proxy, safe for VALORANT.")
		} else {
			set(lblInfo, "Full Bypass: system-wide Discord/UDP + websites (admin).")
		}
	}
	_, _, _ = procInvalidateRect.Call(btnModeFull, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnModeSafe, 0, 0)
}

func getActiveMode() string {
	modeMu.Lock()
	defer modeMu.Unlock()
	return activeMode
}

func setActiveMode(mode string) {
	modeMu.Lock()
	activeMode = mode
	modeMu.Unlock()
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

	enable(btnModeFull, !busy && !eng)
	enable(btnModeSafe, !busy && !eng)
	enable(btnStart, !busy)
	enable(btnDirect, !busy)
	enable(btnWarpCfg, !busy)
	enable(btnCheck, !busy)
	enable(btnRescan, !busy)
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
	return beginEngine(ctx, exePath, args, runDir, true)
}

func beginEngine(ctx context.Context, exePath string, args []string, runDir string, checkCompat bool) error {
	engineMu.Lock()
	defer engineMu.Unlock()

	if engineCmd != nil {
		return errors.New("already running")
	}

	if checkCompat {
		if procs, err := names(ctx); err == nil {
			if bad, why := incompatible(ctx, procs); bad != "" {
				return fmt.Errorf("%s is active; use Vanguard-Safe mode or Direct (%s)", bad, why)
			}
			if procs["goodbyedpi.exe"] || procs["winws.exe"] {
				return errors.New("another DPI engine is running")
			}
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

		if !quitting.Load() && !jobBusy() {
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
	if stopDriver {
		restoreSystemProxy()
		if isAdmin() {
			stopWinDivertDriverBestEffort()
		}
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
			_, _, _ = procKillTimer.Call(mainHwnd, timerIDWarpCheck)
		}
		trayDelete()
		restoreSystemProxy()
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

func startConnect(forceRescan bool) {
	if running() {
		job("Stopping...", func(ctx context.Context) (string, string, error) {
			if err := stop(); err != nil {
				return "", "", err
			}
			return "OFF - website engine stopped", "Owned engine stopped.", nil
		})
		return
	}

	mode := getMode()
	if mode == modeFull && !isAdmin() {
		exe, err := os.Executable()
		if err != nil {
			alert(err.Error())
			return
		}
		args := "--start --mode full"
		if forceRescan {
			args += " --rescan"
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
			appendLog("Administrator permission was not granted. Switch to Vanguard-Safe mode to run without admin.")
			return
		}
		quit()
		return
	}

	statusVerb := "Testing connection..."
	if forceRescan {
		statusVerb = "Re-scanning strategies..."
	}
	job(statusVerb, func(ctx context.Context) (string, string, error) {
		setActiveMode(mode)
		if mode == modeDriverless {
			logLine("Starting Vanguard-Safe (Driverless) mode — no kernel driver loaded...")
		} else {
			logLine("Starting Full Bypass (Discord + UDP) mode...")
		}
		name, status, err := autoConnect(ctx, mode, forceRescan)
		if err != nil {
			return "", "", err
		}
		if name == "direct" {
			return status, status, nil
		}
		return status, "Active (" + name + "): " + status, nil
	})
}

func promptWarpRescan(ep string) {
	if quitting.Load() {
		return
	}
	warpWatchMu.Lock()
	already := warpAlertedEP == ep
	warpAlertedEP = ep
	warpWatchMu.Unlock()
	if already {
		return
	}

	show()
	appendLog("WARP endpoint " + ep + " is no longer responding (likely blocked by firewall).")
	set(lblStatus, "WARP endpoint blocked - re-scan needed")
	refresh()
	if confirm("Your saved WARP endpoint (" + ep + ") is no longer responding — the firewall may have blocked this port.\n\nScan for a new working endpoint and regenerate packetslip-warp.conf now?") {
		action(idBtnWarpCfg)
	}
}

func action(id int) {
	switch id {
	case idBtnModeFull:
		setMode(modeFull)
		appendLog("Selected mode: Full Bypass (Discord + UDP)")

	case idBtnModeSafe:
		setMode(modeDriverless)
		appendLog("Selected mode: Vanguard-Safe (Driverless proxy, no WinDivert)")

	case idBtnStart:
		startConnect(false)

	case idBtnRescan:
		if running() {
			stopForce()
		}
		startConnect(true)

	case idBtnDirect:
		job("Switching to direct network for games and WARP...", func(ctx context.Context) (string, string, error) {
			stopForce()
			diag := directDiagnostics(ctx)
			return "Direct - website engine off", diag, nil
		})

	case idBtnWarpCfg:
		job("Scanning WARP endpoints...", func(ctx context.Context) (string, string, error) {
			logLine("Loading or registering Cloudflare WARP identity...")
			id, src, err := loadOrRegisterWarpIdentity(ctx)
			if err != nil {
				return "", "", err
			}
			logLine("Using WARP identity from: " + src)
			setStatus("Scanning WARP UDP endpoints (188.114.x.x)...")
			logLine("Scanning Cloudflare WARP endpoints with AmneziaWG junk packets (Jc=5)...")
			endpoints, err := scanWarpEndpoints(ctx, id.PrivateKey, 5)
			if err != nil {
				return "", "", err
			}
			best := endpoints[0]
			confPath, err := writeAmneziaWGConfig(id, best.Endpoint)
			if err != nil {
				return "", "", err
			}
			cfg := loadConfig()
			cfg.LastWarpEndpoint = best.Endpoint
			_ = saveConfig(cfg)
			warpWatchMu.Lock()
			warpFailCount = 0
			warpAlertedEP = ""
			warpWatchMu.Unlock()
			var sb strings.Builder
			sb.WriteString("Found responsive WARP endpoints:\r\n")
			for i, ep := range endpoints {
				sb.WriteString(fmt.Sprintf("  %d. %s (%d ms)\r\n", i+1, ep.Endpoint, ep.RTT.Milliseconds()))
			}
			sb.WriteString("Saved AmneziaWG config:\r\n  " + confPath + "\r\n")
			sb.WriteString("Import this .conf file in AmneziaVPN and click Connect.")
			return fmt.Sprintf("WARP ready (%s, %d ms)", best.Endpoint, best.RTT.Milliseconds()), sb.String(), nil
		})

	case idBtnCheck:
		job("Testing connectivity...", func(ctx context.Context) (string, string, error) {
			proxyURL := ""
			if running() && getActiveMode() == modeDriverless {
				proxyURL = driverlessProxyURL
			}
			results := checkAccessWithProxy(ctx, proxyURL)
			okCount, _, summary := accessSummary(results)

			cfg := loadConfig()
			if cfg.LastWarpEndpoint != "" {
				if id, _, ok := loadCachedWarpIdentity(); ok {
					if rtt, wok := checkWarpEndpoint(ctx, cfg.LastWarpEndpoint, id.PrivateKey); wok {
						warpWatchMu.Lock()
						warpFailCount = 0
						warpAlertedEP = ""
						warpWatchMu.Unlock()
						summary += fmt.Sprintf("\r\nWARP endpoint (%s): OK (%d ms)", cfg.LastWarpEndpoint, rtt.Milliseconds())
					} else {
						summary += fmt.Sprintf("\r\nWARP endpoint (%s): BLOCKED / UNREACHABLE", cfg.LastWarpEndpoint)
						ep := cfg.LastWarpEndpoint
						ui(func() { promptWarpRescan(ep) })
					}
				}
			}

			if running() {
				return fmt.Sprintf("RUNNING - %d/%d HTTPS OK", okCount, len(results)), summary, nil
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

func statusColor() uintptr {
	s := strings.ToLower(statusStr)
	switch {
	case strings.HasPrefix(s, "running"):
		return colDotOk
	case strings.HasPrefix(s, "testing"), strings.HasPrefix(s, "checking"), strings.HasPrefix(s, "stopping"), strings.HasPrefix(s, "switching"), strings.HasPrefix(s, "flushing"), strings.HasPrefix(s, "activating"), strings.HasPrefix(s, "re-scanning"), strings.HasPrefix(s, "scanning"):
		return colDotWarn
	case strings.Contains(s, "error"), strings.Contains(s, "failed"), strings.Contains(s, "mismatch"), strings.Contains(s, "active; use direct"), strings.Contains(s, "blocked"):
		return colDotErr
	default:
		return colDotIdle
	}
}

func drawButton(dis *drawItemStruct) {
	if dis == nil || dis.Hdc == 0 {
		return
	}
	hdc := dis.Hdc
	rc := dis.RcItem

	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brushBg)

	pressed := dis.ItemState&odsSelected != 0
	disabled := dis.ItemState&odsDisabled != 0

	var bgCol, bdrCol, txtCol uintptr
	switch dis.CtlID {
	case idBtnModeFull:
		if getMode() == modeFull {
			bgCol, bdrCol, txtCol = colBlueDis, colBlue, colText
		} else {
			bgCol, bdrCol, txtCol = colSecBg, colSecBdr, colMuted
		}
		if pressed {
			bgCol = colSecPr
		}
		if disabled && getMode() != modeFull {
			bgCol, bdrCol, txtCol = colSecDis, colBorder, colMuted
		}
	case idBtnModeSafe:
		if getMode() == modeDriverless {
			bgCol, bdrCol, txtCol = colBlueDis, colBlue, colText
		} else {
			bgCol, bdrCol, txtCol = colSecBg, colSecBdr, colMuted
		}
		if pressed {
			bgCol = colSecPr
		}
		if disabled && getMode() != modeDriverless {
			bgCol, bdrCol, txtCol = colSecDis, colBorder, colMuted
		}
	case idBtnStart:
		if running() {
			bgCol, bdrCol, txtCol = colRed, colRed, colText
			if pressed {
				bgCol, bdrCol = colRedPr, colRedPr
			}
		} else {
			bgCol, bdrCol, txtCol = colBlue, colBlue, colText
			if pressed {
				bgCol, bdrCol = colBluePr, colBluePr
			}
		}
		if disabled {
			bgCol, bdrCol, txtCol = colBlueDis, colBlueDis, colMuted
		}
	case idBtnQuit:
		bgCol, bdrCol, txtCol = colQuitBg, colQuitBdr, colQuitTxt
		if pressed {
			bgCol = colQuitPr
		}
	default:
		bgCol, bdrCol, txtCol = colSecBg, colSecBdr, colText
		if pressed {
			bgCol = colSecPr
		}
		if disabled {
			bgCol, bdrCol, txtCol = colSecDis, colBorder, colMuted
		}
	}

	br, _, _ := procCreateSolidBrush.Call(bgCol)
	pen, _, _ := procCreatePen.Call(0, 1, bdrCol)
	oldBr, _, _ := procSelectObject.Call(hdc, br)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	r := dp(10)
	_, _, _ = procRoundRect.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom), uintptr(r), uintptr(r))
	_, _, _ = procSelectObject.Call(hdc, oldBr)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(br)
	_, _, _ = procDeleteObject.Call(pen)

	n, _, _ := procGetWindowTextLengthW.Call(dis.HwndItem)
	buf := make([]uint16, n+2)
	_, _, _ = procGetWindowTextW.Call(dis.HwndItem, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))

	_, _, _ = procSetBkMode.Call(hdc, transparentBk)
	_, _, _ = procSetTextColor.Call(hdc, txtCol)
	oldFont, _, _ := procSelectObject.Call(hdc, hFontBtn)
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&buf[0])), uintptr(^uint32(0)), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
	if oldFont != 0 {
		_, _, _ = procSelectObject.Call(hdc, oldFont)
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
		if lParam != 0 && uint16((wParam>>16)&0xFFFF) != 0 {
			return 0
		}
		id := int(wParam & 0xFFFF)
		action(id)
		return 0

	case wmDrawItem:
		if lParam != 0 {
			drawButton((*drawItemStruct)(unsafe.Pointer(lParam)))
			return 1
		}

	case wmCtlColorStatic:
		hdc := wParam
		ctrl := lParam
		if ctrl == editLog {
			_, _, _ = procSetTextColor.Call(hdc, colLogText)
			_, _, _ = procSetBkColor.Call(hdc, colSurface)
			return brushSurface
		}
		_, _, _ = procSetBkMode.Call(hdc, transparentBk)
		switch ctrl {
		case lblTitle:
			_, _, _ = procSetTextColor.Call(hdc, colText)
		case lblStatus:
			_, _, _ = procSetTextColor.Call(hdc, colText)
		default:
			_, _, _ = procSetTextColor.Call(hdc, colMuted)
		}
		return brushBg

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			oldBr, _, _ := procSelectObject.Call(hdc, brushSurface)
			oldPen, _, _ := procSelectObject.Call(hdc, penBorder)
			r := dp(10)
			_, _, _ = procRoundRect.Call(hdc, uintptr(logCardRect.Left), uintptr(logCardRect.Top), uintptr(logCardRect.Right), uintptr(logCardRect.Bottom), uintptr(r), uintptr(r))
			_, _, _ = procSelectObject.Call(hdc, oldBr)
			_, _, _ = procSelectObject.Call(hdc, oldPen)

			dCol := statusColor()
			dBr, _, _ := procCreateSolidBrush.Call(dCol)
			dPen, _, _ := procCreatePen.Call(0, 1, dCol)
			oldDBr, _, _ := procSelectObject.Call(hdc, dBr)
			oldDPen, _, _ := procSelectObject.Call(hdc, dPen)
			_, _, _ = procEllipse.Call(hdc, uintptr(dotRect.Left), uintptr(dotRect.Top), uintptr(dotRect.Right), uintptr(dotRect.Bottom))
			_, _, _ = procSelectObject.Call(hdc, oldDBr)
			_, _, _ = procSelectObject.Call(hdc, oldDPen)
			_, _, _ = procDeleteObject.Call(dBr)
			_, _, _ = procDeleteObject.Call(dPen)

			_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmTimer:
		if wParam == timerIDCompat && running() && getActiveMode() == modeFull {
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
		if wParam == timerIDWarpCheck && !jobBusy() && !quitting.Load() {
			cfg := loadConfig()
			ep := cfg.LastWarpEndpoint
			if ep != "" {
				if id, _, ok := loadCachedWarpIdentity(); ok {
					warpWatchMu.Lock()
					busy := warpCheckBusy || warpAlertedEP == ep
					if !busy {
						warpCheckBusy = true
					}
					warpWatchMu.Unlock()
					if !busy {
						go func(targetEP, privKey string) {
							defer func() {
								warpWatchMu.Lock()
								warpCheckBusy = false
								warpWatchMu.Unlock()
							}()
							_, wok := checkWarpEndpoint(appCtx, targetEP, privKey)
							if wok {
								warpWatchMu.Lock()
								warpFailCount = 0
								warpWatchMu.Unlock()
								return
							}
							warpWatchMu.Lock()
							warpFailCount++
							fails := warpFailCount
							warpWatchMu.Unlock()
							if fails >= 2 && !quitting.Load() {
								ui(func() { promptWarpRescan(targetEP) })
							}
						}(ep, id.PrivateKey)
					}
				}
			}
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

	if procSetProcessDpiAwarenessCtx.Find() == nil {
		_, _, _ = procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
	} else if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 {
			dpi = int32(d)
		}
	}

	cfg := loadConfig()
	currentMode = cfg.LastMode
	if currentMode != modeDriverless {
		currentMode = modeFull
	}

	startImmediately := false
	forceRescan := false
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--start":
			startImmediately = true
		case "--rescan":
			forceRescan = true
		case "--alternate":
			presetAlt.Store(true)
		case "--mode":
			if i+1 < len(os.Args) {
				i++
				if os.Args[i] == modeDriverless {
					currentMode = modeDriverless
				} else if os.Args[i] == modeFull {
					currentMode = modeFull
				}
			}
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

	brushBg, _, _ = procCreateSolidBrush.Call(colBg)
	brushSurface, _, _ = procCreateSolidBrush.Call(colSurface)
	penBorder, _, _ = procCreatePen.Call(0, 1, colBorder)

	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(wnd)
	wc.HInstance = hInst
	wc.HIcon = hIcon
	wc.HCursor = hCursor
	wc.HbrBackground = brushBg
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
		cwUseDefault, cwUseDefault, uintptr(dp(548)), uintptr(dp(578)),
		0, 0, hInst, 0,
	)
	if mainHwnd == 0 {
		alert("Could not create window")
		return
	}

	dark := uint32(1)
	corner := uint32(dwmwcpRound)
	caption := uint32(colBg)
	if procDwmSetWindowAttribute.Find() == nil {
		_, _, _ = procDwmSetWindowAttribute.Call(mainHwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
		_, _, _ = procDwmSetWindowAttribute.Call(mainHwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))
		_, _, _ = procDwmSetWindowAttribute.Call(mainHwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&caption)), unsafe.Sizeof(caption))
	}

	mkFont := func(px int32, weight uintptr, face string) uintptr {
		h, _, _ := procCreateFontW.Call(
			uintptr(^uint32(dp(px)-1)+1), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0,
			uintptr(unsafe.Pointer(u16(face))),
		)
		return h
	}
	hFont = mkFont(14, 400, "Segoe UI")
	hFontBtn = mkFont(15, 600, "Segoe UI")
	hFontBold = mkFont(26, 700, "Segoe UI")
	hFontMono = mkFont(13, 400, "Consolas")
	if hFont == 0 {
		hFont, _, _ = procGetStockObject.Call(17)
	}
	if hFontBtn == 0 {
		hFontBtn = hFont
	}
	if hFontBold == 0 {
		hFontBold = hFont
	}
	if hFontMono == 0 {
		hFontMono = hFont
	}

	var crc rect
	_, _, _ = procGetClientRect.Call(mainHwnd, uintptr(unsafe.Pointer(&crc)))
	margin := dp(24)
	cw := crc.Right - margin*2
	if cw < dp(360) {
		cw = dp(476)
	}
	lblTitle = child("STATIC", winTitle, 0, 0, margin, dp(16), cw, dp(34), 0, hFontBold)
	lblSub = child("STATIC", "Steam  •  Discord  •  Riot  •  WARP", 0, 0, margin, dp(52), cw, dp(20), 0, hFont)

	dotRect = rect{Left: margin, Top: dp(85), Right: margin + dp(10), Bottom: dp(95)}
	lblStatus = child("STATIC", statusStr, 0, 0, margin+dp(18), dp(80), cw-dp(18), dp(22), 0, hFontBtn)

	modeGap := dp(8)
	mw := (cw - modeGap) / 2
	btnModeFull = child("BUTTON", "Full Bypass (Discord + UDP)", bsOwnerDraw|wsTabStop, 0, margin, dp(114), mw, dp(34), idBtnModeFull, hFont)
	btnModeSafe = child("BUTTON", "Vanguard-Safe (No Driver)", bsOwnerDraw|wsTabStop, 0, margin+mw+modeGap, dp(114), cw-mw-modeGap, dp(34), idBtnModeSafe, hFont)

	btnStart = child("BUTTON", "Start website access", bsOwnerDraw|wsTabStop, 0, margin, dp(156), cw, dp(42), idBtnStart, hFontBtn)
	btnDirect = child("BUTTON", "Game / WARP (direct)", bsOwnerDraw|wsTabStop, 0, margin, dp(206), mw, dp(36), idBtnDirect, hFontBtn)
	btnWarpCfg = child("BUTTON", "WARP Config (AmneziaWG)", bsOwnerDraw|wsTabStop, 0, margin+mw+modeGap, dp(206), cw-mw-modeGap, dp(36), idBtnWarpCfg, hFontBtn)
	lblInfo = child("STATIC", "", 0, 0, margin, dp(250), cw, dp(20), 0, hFont)

	logCardRect = rect{Left: margin, Top: dp(276), Right: margin + cw, Bottom: dp(436)}
	pad := dp(10)
	editLog = child("EDIT", "", esMultiline|esAutoVScroll|esReadOnly|wsVScroll, 0, margin+pad, dp(276)+pad, cw-pad*2, dp(160)-pad*2, idEditLog, hFontMono)
	if editLog != 0 && procSetWindowTheme.Find() == nil {
		_, _, _ = procSetWindowTheme.Call(editLog, uintptr(unsafe.Pointer(u16("DarkMode_Explorer"))), 0)
	}

	gap := dp(8)
	bw := (cw - gap*3) / 4
	btnCheck = child("BUTTON", "Check", bsOwnerDraw|wsTabStop, 0, margin, dp(448), bw, dp(34), idBtnCheck, hFontBtn)
	btnRescan = child("BUTTON", "Re-scan", bsOwnerDraw|wsTabStop, 0, margin+bw+gap, dp(448), bw, dp(34), idBtnRescan, hFontBtn)
	btnSave = child("BUTTON", "Save", bsOwnerDraw|wsTabStop, 0, margin+(bw+gap)*2, dp(448), bw, dp(34), idBtnSave, hFontBtn)
	btnQuit = child("BUTTON", "Quit", bsOwnerDraw|wsTabStop, 0, margin+(bw+gap)*3, dp(448), cw-(bw+gap)*3, dp(34), idBtnQuit, hFontBtn)
	lblFooter = child("STATIC", "Minimize to keep in tray. Close or Quit stops the engine.", 0, 0, margin, dp(490), cw, dp(20), 0, hFont)

	setMode(getMode())
	trayAdd()
	if !trayAdded.Load() {
		appendLog("Tray registration failed; minimize will stay on taskbar.")
	}

	appendLog("Ready. Pick Full Bypass (Discord + UDP) or Vanguard-Safe (No Driver), then press Start.")
	refresh()

	_, _, _ = procSetTimer.Call(mainHwnd, timerIDCompat, 3000, 0)
	_, _, _ = procSetTimer.Call(mainHwnd, timerIDWarpCheck, 30000, 0)

	if startImmediately {
		startConnect(forceRescan)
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
