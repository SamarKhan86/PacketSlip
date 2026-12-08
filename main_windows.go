package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	winClassName = "PacketSlipWindowV1"
	winTitle     = "PacketSlip"
	trayTip      = "PacketSlip - double-click to open"

	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsClipChildren = 0x02000000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsBorder       = 0x00800000

	esAutoHScroll = 0x0080
	esUppercase   = 0x0008
	emSetLimitTxt = 0x00C5

	bsOwnerDraw = 0x0000000B

	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorEdit   = 0x0133
	wmDpiChanged     = 0x02E0
	wmLButtonUp      = 0x0202
	wmLButtonDb      = 0x0203
	wmRButtonUp      = 0x0205
	wmAppTray        = 0x8001
	wmAppUI          = 0x8002

	odsSelected = 0x0001
	odsDisabled = 0x0004
	odsFocus    = 0x0010

	dtLeft        = 0x0000
	dtCenter      = 0x0001
	dtRight       = 0x0002
	dtVCenter     = 0x0004
	dtWordBreak   = 0x0010
	dtSingleLine  = 0x0020
	dtNoPrefix    = 0x0800
	dtEndEllipsis = 0x8000

	transparentBk = 1
	srcCopy       = 0x00CC0020

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwaCaptionColor           = 35
	dwmwcpRound                 = 2

	swpNoZOrder     = 0x0004
	swpNoMove       = 0x0002
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	// Stitch dark design system tokens (Win32 COLORREF = 0x00BBGGRR)
	colBg          = 0x001B1311 // #11131B
	colSurfLowest  = 0x00160E0C // #0C0E16
	colSurfLow     = 0x00231B19 // #191B23
	colSurf        = 0x00271F1D // #1D1F27
	colSurfHigh    = 0x00322A28 // #282A32
	colSurfHighest = 0x003D3432 // #32343D
	colBorder      = 0x00554643 // #434655
	colOutline     = 0x00A0908D // #8D90A0
	colText        = 0x00EDE2E1 // #E1E2ED
	colSubtext     = 0x00D7C6C3 // #C3C6D7
	colPrimary     = 0x00FFC5B4 // #B4C5FF
	colBlue        = 0x00EB6325 // #2563EB
	colBluePr      = 0x00D84E1D // #1D4ED8
	colBlueDis     = 0x005F3A1E // #1E3A5F
	colOnBlue      = 0x00FFEFEE // #EEEFFF
	colGreenBg     = 0x00346516 // #166534
	colGreenTxt    = 0x00E7FCDC // #DCFCE7
	colGreenDot    = 0x0099D334 // #34D399
	colErrBg       = 0x000A0093 // #93000A
	colErrPr       = 0x0008007A // #7A0008
	colErrTxt      = 0x00D6DAFF // #FFDAD6
	colWarnDot     = 0x000B9EF5 // #F59E0B
	colErrDot      = 0x004444EF // #EF4444

	sizeMinimized = 1

	swHide       = 0
	swShow       = 5
	swRestore    = 9
	cwUseDefault = 0x80000000

	idcArrow    = 32512
	idiApp      = 32512
	smCxIcon    = 11
	smCyIcon    = 12
	smCxSmIcon  = 49
	smCySmIcon  = 50
	iconSmall   = 0
	iconBig     = 1
	diNormal    = 0x0003
	mbOK        = 0x00000000
	mbYesNo     = 0x00000004
	mbIconInfo  = 0x00000040
	mbIconWarn  = 0x00000030
	idYes       = 6

	nimAdd     = 0x00000000
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	tpmRightBtn = 0x0002
	tpmRetCmd   = 0x0100

	timerIDCompat    = 1
	timerIDWarpCheck = 2
	timerIDSession   = 3

	idBtnModeLocal  = 101
	idBtnModeOnline = 102
	idBtnPrimary    = 103
	idBtnDisconnect = 104
	idBtnDetails     = 105
	idBtnQuit        = 106
	idBtnSwitchRoute = 107
	idEditLicense    = 108
	idBtnActivate    = 109
	idBtnGetKey      = 110

	idMenuOpen       = 201
	idMenuHide       = 202
	idMenuDisconnect = 203
	idMenuCheck      = 204
	idMenuFlushDNS   = 205
	idMenuQuit       = 206

	modeLocal  = 0
	modeOnline = 1

	viewConnect   = 0
	viewDashboard = 1
	viewActivate  = 2
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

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
	procMoveWindow                = modUser32.NewProc("MoveWindow")
	procSetWindowPos              = modUser32.NewProc("SetWindowPos")
	procAdjustWindowRectEx        = modUser32.NewProc("AdjustWindowRectEx")
	procAdjustWindowRectExForDpi  = modUser32.NewProc("AdjustWindowRectExForDpi")
	procGetDpiForWindow           = modUser32.NewProc("GetDpiForWindow")
	procLoadIconW                 = modUser32.NewProc("LoadIconW")
	procCreateIconFromResourceEx  = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon               = modUser32.NewProc("DestroyIcon")
	procDrawIconEx                = modUser32.NewProc("DrawIconEx")
	procGetSystemMetrics          = modUser32.NewProc("GetSystemMetrics")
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

	procCreateFontW            = modGdi32.NewProc("CreateFontW")
	procGetStockObject         = modGdi32.NewProc("GetStockObject")
	procCreateSolidBrush       = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen              = modGdi32.NewProc("CreatePen")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procSetTextColor           = modGdi32.NewProc("SetTextColor")
	procSetBkMode              = modGdi32.NewProc("SetBkMode")
	procSetBkColor             = modGdi32.NewProc("SetBkColor")
	procRoundRect              = modGdi32.NewProc("RoundRect")
	procEllipse                = modGdi32.NewProc("Ellipse")
	procMoveToEx               = modGdi32.NewProc("MoveToEx")
	procLineTo                 = modGdi32.NewProc("LineTo")
	procPolygon                = modGdi32.NewProc("Polygon")
	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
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

var (
	appCtx    context.Context
	appCancel context.CancelFunc
	uiThread  uint32

	mainHwnd uintptr
	hInst    uintptr

	hFontDisplay    uintptr
	hFontHeadline   uintptr
	hFontTitle      uintptr
	hFontTitleLg    uintptr
	hFontBody       uintptr
	hFontSmall      uintptr
	hFontBtn        uintptr
	hFontLabel      uintptr
	hFontMono       uintptr
	hFontMonoLg     uintptr

	brushSurf       uintptr
	brushSurfLowest uintptr
	appIconBig      uintptr
	appIconSmall    uintptr
	appIconHeader   uintptr
	dpi             int32 = 96

	btnModeLocal   uintptr
	btnModeOnline  uintptr
	btnPrimary     uintptr
	btnDisconnect  uintptr
	btnDetails     uintptr
	btnQuit        uintptr
	btnSwitchRoute uintptr
	editLicense    uintptr
	btnActivate    uintptr
	btnGetKey      uintptr

	trayAdded    atomic.Bool
	wmTaskbarCrt uint32
	quitting     atomic.Bool
	quitOnce     sync.Once

	uiMu    sync.Mutex
	uiQueue []func()

	busyMu sync.Mutex
	isBusy bool

	logMu       sync.Mutex
	historyLogs []string

	// UI and session state
	licensed           bool
	licenseKeyMasked   string
	licenseErrText     string
	licenseActivating  bool
	connMode           = modeLocal
	uiView             = viewConnect
	sessionConnected   bool
	sessionStartedAt   time.Time
	sessionLatencyMs   int64
	onlineReady        bool
	onlineNeedsRefresh bool
	pausedNotice       bool
	detailsExpanded    bool
	statusBadgeText    = "Ready to connect"
	statusLevel        = "idle" // idle | busy | connected | error
	panelTitleText     = "Ready when you are"
	panelDescText      = "Select a mode below, then press Start website access to connect."
	busyButtonText     = "Connecting..."
	serviceOK          = [4]bool{false, false, false, false} // Steam, Reddit, Discord, Games

	engineMu     sync.Mutex
	engineCmd    *exec.Cmd
	engineJob    *processJob
	engineDone   chan struct{}
	engineRunDir string
	engineLogF   *os.File

	warpWatchMu   sync.Mutex
	warpCheckBusy bool
	errFirstTimeSetupBlocked = errors.New("First-time setup is blocked on this network. Use mobile hotspot once, click Setup online, then switch back to Wi-Fi.")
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

func setCtrlText(hwnd uintptr, text string) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16(text))))
	_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
}

func enableCtrl(hwnd uintptr, on bool) {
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

func showCtrl(hwnd uintptr, visible bool) {
	if hwnd == 0 {
		return
	}
	cmd := uintptr(swHide)
	if visible {
		cmd = swShow
	}
	_, _, _ = procShowWindow.Call(hwnd, cmd)
}

func moveCtrl(hwnd uintptr, x, y, w, h int32) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

func logLine(s string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	logMu.Lock()
	historyLogs = append(historyLogs, time.Now().Format("15:04:05")+"  "+s)
	if len(historyLogs) > 250 {
		historyLogs = historyLogs[len(historyLogs)-250:]
	}
	logMu.Unlock()
}

func jobBusy() bool {
	busyMu.Lock()
	defer busyMu.Unlock()
	return isBusy
}

func setStatus(s string) {
	ui(func() {
		if jobBusy() {
			panelTitleText = s
			invalidateMain()
		}
	})
}

func invalidateMain() {
	if mainHwnd != 0 && !quitting.Load() {
		_, _, _ = procInvalidateRect.Call(mainHwnd, 0, 0)
	}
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

func createAppIcon(size int32) uintptr {
	if len(embeddedLogoPNG) == 0 || size <= 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&embeddedLogoPNG[0])),
		uintptr(len(embeddedLogoPNG)),
		1,
		0x00030000,
		uintptr(size),
		uintptr(size),
		0,
	)
	return h
}

func trayAdd() {
	if mainHwnd == 0 || quitting.Load() {
		return
	}
	hIcon := appIconSmall
	if hIcon == 0 {
		hIcon, _, _ = procLoadIconW.Call(0, idiApp)
	}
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

func dashboardExtraH() int32 {
	if uiView == viewDashboard && connMode == modeLocal {
		return dp(26)
	}
	return 0
}

func desiredClientSize() (int32, int32) {
	var cw, ch int32
	if uiView == viewActivate {
		return dp(520), dp(376)
	}
	if uiView == viewDashboard {
		cw = dp(620)
		ch = dp(548) + dashboardExtraH()
	} else {
		cw = dp(560)
		ch = dp(474)
	}
	if detailsExpanded {
		ch += dp(88)
	}
	return cw, ch
}

func adjustRectForDpi(wr *rect, style uint32) {
	if procAdjustWindowRectExForDpi.Find() == nil && dpi >= 96 {
		_, _, _ = procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(wr)), uintptr(style), 0, 0, uintptr(dpi))
		return
	}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(wr)), uintptr(style), 0, 0)
}

func syncWindowDpi() {
	if mainHwnd != 0 && procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(mainHwnd); d >= 96 {
			dpi = int32(d)
		}
	}
}

func resizeToDesired() {
	if mainHwnd == 0 {
		return
	}
	syncWindowDpi()
	cw, ch := desiredClientSize()
	var cur rect
	_, _, _ = procGetClientRect.Call(mainHwnd, uintptr(unsafe.Pointer(&cur)))
	if cur.Right == cw && cur.Bottom == ch {
		return
	}
	wr := rect{Left: 0, Top: 0, Right: cw, Bottom: ch}
	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChildren | wsVisible)
	adjustRectForDpi(&wr, style)
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	_, _, _ = procSetWindowPos.Call(mainHwnd, 0, 0, 0, uintptr(winW), uintptr(winH), swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
}

func layoutControls() {
	if mainHwnd == 0 {
		return
	}
	resizeToDesired()

	var crc rect
	_, _, _ = procGetClientRect.Call(mainHwnd, uintptr(unsafe.Pointer(&crc)))
	cw, _ := desiredClientSize()
	if crc.Right > 0 {
		cw = crc.Right
	}
	margin := dp(24)
	contentW := cw - margin*2

	if uiView == viewActivate {
		showCtrl(btnModeLocal, false)
		showCtrl(btnModeOnline, false)
		showCtrl(btnPrimary, false)
		showCtrl(btnDisconnect, false)
		showCtrl(btnDetails, false)
		showCtrl(btnSwitchRoute, false)
		showCtrl(editLicense, true)
		showCtrl(btnActivate, true)
		showCtrl(btnGetKey, true)

		moveCtrl(editLicense, margin+dp(12), dp(192), contentW-dp(24), dp(28))
		moveCtrl(btnActivate, margin, dp(254), contentW, dp(44))
		moveCtrl(btnGetKey, margin, dp(316), dp(136), dp(36))
		moveCtrl(btnQuit, cw-margin-dp(92), dp(316), dp(92), dp(36))
	} else if uiView == viewDashboard {
		showCtrl(editLicense, false)
		showCtrl(btnActivate, false)
		showCtrl(btnGetKey, false)
		showCtrl(btnModeLocal, true)
		showCtrl(btnModeOnline, true)
		showCtrl(btnDetails, true)
		showCtrl(btnPrimary, false)
		showCtrl(btnDisconnect, true)

		moveCtrl(btnDisconnect, cw-margin-dp(132), dp(82), dp(132), dp(38))

		segTrackW := dp(262)
		segX := cw - margin - dp(10) - segTrackW + dp(4)
		segW := (segTrackW - dp(12)) / 2
		moveCtrl(btnModeLocal, segX, dp(159), segW, dp(34))
		moveCtrl(btnModeOnline, segX+segW+dp(4), dp(159), segW, dp(34))

		extra := dashboardExtraH()
		moveCtrl(btnDetails, margin, dp(496)+extra, dp(152), dp(30))
		moveCtrl(btnQuit, cw-margin-dp(92), dp(493)+extra, dp(92), dp(36))
		if connMode == modeOnline && sessionConnected {
			showCtrl(btnSwitchRoute, true)
			moveCtrl(btnSwitchRoute, cw-margin-dp(92)-dp(10)-dp(176), dp(493)+extra, dp(176), dp(36))
		} else {
			showCtrl(btnSwitchRoute, false)
		}
	} else {
		showCtrl(editLicense, false)
		showCtrl(btnActivate, false)
		showCtrl(btnGetKey, false)
		showCtrl(btnModeLocal, true)
		showCtrl(btnModeOnline, true)
		showCtrl(btnDetails, true)
		showCtrl(btnPrimary, true)
		showCtrl(btnDisconnect, false)
		showCtrl(btnSwitchRoute, false)

		segGap := dp(6)
		segPad := dp(5)
		segW := (contentW - segPad*2 - segGap) / 2
		moveCtrl(btnModeLocal, margin+segPad, dp(287), segW, dp(42))
		moveCtrl(btnModeOnline, margin+segPad+segW+segGap, dp(287), contentW-segPad*2-segW-segGap, dp(42))

		moveCtrl(btnPrimary, margin, dp(352), contentW, dp(46))

		moveCtrl(btnDetails, margin, dp(418), dp(152), dp(30))
		moveCtrl(btnQuit, cw-margin-dp(92), dp(415), dp(92), dp(36))
	}
}

func syncIdleCopy() {
	if jobBusy() || sessionConnected {
		return
	}
	if onlineNeedsRefresh && connMode == modeOnline {
		statusBadgeText = "Setup needed"
		statusLevel = "error"
		panelTitleText = "Online route needs refresh"
		panelDescText = "Route expired. Click Setup online (if blocked on Wi-Fi, use mobile hotspot once, then switch back)."
		return
	}
	if pausedNotice {
		statusBadgeText = "Paused"
		statusLevel = "idle"
		panelTitleText = "Connection paused"
		panelDescText = "Press Start website access whenever you are ready to resume."
		return
	}
	if connMode == modeOnline {
		if onlineReady {
			statusBadgeText = "Online ready"
			statusLevel = "idle"
			panelTitleText = "Online route ready"
			panelDescText = "Your online setup is complete. Press Start website access to connect."
		} else {
			statusBadgeText = "Setup needed"
			statusLevel = "idle"
			if _, _, hasProfile := loadCachedWarpIdentity(); !hasProfile {
				panelTitleText = "First-time online setup"
				panelDescText = "First time? Connect to mobile hotspot once, click Setup online, then switch back to Wi-Fi."
			} else {
				panelTitleText = "Online setup required"
				panelDescText = "Click Setup online to find a route (if blocked on Wi-Fi, use mobile hotspot once, then switch back)."
			}
		}
		return
	}
	statusBadgeText = "Ready to connect"
	statusLevel = "idle"
	panelTitleText = "Ready when you are"
	panelDescText = "Select a mode below, then press Start website access to connect."
}

func refresh() {
	if mainHwnd == 0 || quitting.Load() {
		return
	}
	if !licensed {
		uiView = viewActivate
		statusBadgeText = "Activation required"
		if licenseActivating {
			statusBadgeText = "Activating..."
			statusLevel = "busy"
			setCtrlText(btnActivate, "Activating...")
		} else {
			statusLevel = "idle"
			setCtrlText(btnActivate, "Activate PacketSlip")
		}
		enableCtrl(editLicense, !licenseActivating)
		enableCtrl(btnActivate, !licenseActivating)
		layoutControls()
		_, _, _ = procInvalidateRect.Call(mainHwnd, 0, 0)
		return
	}
	busy := jobBusy()
	if !busy && !sessionConnected {
		syncIdleCopy()
	}

	if uiView == viewDashboard && sessionConnected {
		statusBadgeText = "Connected"
		statusLevel = "connected"
	}

	if busy {
		setCtrlText(btnPrimary, busyButtonText)
	} else if connMode == modeOnline && !onlineReady {
		setCtrlText(btnPrimary, "Setup online")
	} else {
		setCtrlText(btnPrimary, "Start website access")
	}

	if detailsExpanded {
		setCtrlText(btnDetails, "Hide details")
	} else {
		setCtrlText(btnDetails, "Connection details")
	}

	enableCtrl(btnModeLocal, !busy)
	enableCtrl(btnModeOnline, !busy)
	enableCtrl(btnPrimary, !busy)
	enableCtrl(btnDisconnect, !busy)
	enableCtrl(btnSwitchRoute, !busy)
	enableCtrl(btnDetails, true)
	enableCtrl(btnQuit, true)

	layoutControls()
	_, _, _ = procInvalidateRect.Call(btnModeLocal, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnModeOnline, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnPrimary, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnDisconnect, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnSwitchRoute, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnDetails, 0, 0)
	_, _, _ = procInvalidateRect.Call(btnQuit, 0, 0)
	invalidateMain()
}

func job(badgeText, titleText, descText, btnText string, work func(context.Context) error) {
	busyMu.Lock()
	if isBusy || quitting.Load() {
		busyMu.Unlock()
		return
	}
	isBusy = true
	busyMu.Unlock()

	statusBadgeText = badgeText
	statusLevel = "busy"
	panelTitleText = titleText
	panelDescText = descText
	busyButtonText = btnText
	pausedNotice = false
	refresh()

	go func() {
		err := work(appCtx)
		if quitting.Load() {
			return
		}
		ui(func() {
			busyMu.Lock()
			isBusy = false
			busyMu.Unlock()

			if err != nil && !errors.Is(err, context.Canceled) {
				logLine("Error: " + err.Error())
				if !sessionConnected {
					statusBadgeText = "Attention"
					statusLevel = "error"
					panelTitleText = "Could not complete request"
					panelDescText = err.Error()
				}
			} else if !sessionConnected {
				syncIdleCopy()
			}
			refresh()
			if errors.Is(err, errFirstTimeSetupBlocked) {
				alert("First-time online setup is blocked on this network.\n\nTo complete one-time setup:\n1. Connect your PC to a mobile hotspot (or open network).\n2. Click \"Setup online\" in PacketSlip.\n3. Switch back to your regular Wi-Fi and click \"Start website access\".")
			}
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
			return "Game client", p + " active"
		}
	}
	if procs["warp-svc.exe"] || procs["cloudflare warp.exe"] || procs["warp-cli.exe"] {
		return warpStatusIncompatible(warpStatus(ctx))
	}
	return "", ""
}

func begin(ctx context.Context, exePath string, args []string, runDir string) error {
	engineMu.Lock()
	defer engineMu.Unlock()

	if engineCmd != nil {
		return errors.New("already connected")
	}

	if procs, err := names(ctx); err == nil {
		if bad, _ := incompatible(ctx, procs); bad != "" {
			return fmt.Errorf("%s is active; close it or use Setup online", bad)
		}
		if procs["goodbyedpi.exe"] || procs["winws.exe"] {
			return errors.New("another network optimizer process is already running")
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
				if sessionConnected && connMode == modeLocal {
					sessionConnected = false
					uiView = viewConnect
					pausedNotice = true
					syncIdleCopy()
					refresh()
				}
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
		return errors.New("not running")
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
			_, _, _ = procKillTimer.Call(mainHwnd, timerIDWarpCheck)
			_, _, _ = procKillTimer.Call(mainHwnd, timerIDSession)
		}
		trayDelete()
		stopForce()
		stopOnlineTunnel()

		if currentThreadID() == uiThread && mainHwnd != 0 {
			_, _, _ = procDestroyWindow.Call(mainHwnd)
			_, _, _ = procPostQuitMessage.Call(0)
		} else if mainHwnd != 0 {
			_, _, _ = procPostMessageW.Call(mainHwnd, wmClose, 0, 0)
		}
	})
}

func measureLocalLatencyMs(ctx context.Context) int64 {
	start := time.Now()
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", "1.1.1.1:443")
	if err != nil {
		c, err = d.DialContext(ctx, "tcp", "store.steampowered.com:443")
		if err != nil {
			return 0
		}
	}
	_ = c.Close()
	ms := time.Since(start).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return ms
}

func computeServices(results []probeResult, onlineMode bool) [4]bool {
	var st [4]bool
	for _, r := range results {
		if !r.OK {
			continue
		}
		switch r.Host {
		case "store.steampowered.com", "steamcommunity.com":
			st[0] = true
		case "www.reddit.com":
			st[1] = true
		case "discord.com":
			st[2] = true
		}
	}
	if onlineMode {
		st[3] = true
	}
	return st
}

func startLocalSession() {
	if !isAdmin() {
		exe, err := os.Executable()
		if err != nil {
			alert(err.Error())
			return
		}
		r, _, _ := procShellExecuteW.Call(
			mainHwnd,
			uintptr(unsafe.Pointer(u16("runas"))),
			uintptr(unsafe.Pointer(u16(exe))),
			uintptr(unsafe.Pointer(u16("--start"))),
			0,
			swShow,
		)
		if r <= 32 {
			ui(func() {
				statusBadgeText = "Permission needed"
				statusLevel = "error"
				panelTitleText = "Administrator access was not granted"
				panelDescText = "Approve the prompt to start local routing, or choose Setup online."
				refresh()
			})
			return
		}
		quit()
		return
	}

	job("Connecting...", "Starting local routing...", "Preparing your connection and verifying services.", "Connecting...", func(ctx context.Context) error {
		stopOnlineTunnel()
		_, _, err := autoConnect(ctx, false)
		if err != nil {
			return err
		}
		results := checkAccess(ctx)
		lat := measureLocalLatencyMs(ctx)
		svc := computeServices(results, false)
		ui(func() {
			sessionConnected = true
			sessionStartedAt = time.Now()
			sessionLatencyMs = lat
			serviceOK = svc
			pausedNotice = false
			uiView = viewDashboard
		})
		return nil
	})
}

func runOnlineSetup() {
	job("Setting up...", "Preparing online route...", "Registering profile and testing the fastest connection route.", "Setting up...", func(ctx context.Context) error {
		id, _, err := loadOrRegisterWarpIdentity(ctx)
		if err != nil {
			return errFirstTimeSetupBlocked
		}
		endpoints, err := scanAllWarpEndpoints(ctx, id.PrivateKey)
		if err != nil {
			return errors.New("No open online route found on this network right now.")
		}
		best := endpoints[0]
		if _, err := writeAmneziaWGConfig(id, best.Endpoint); err != nil {
			return err
		}
		cfg := loadConfig()
		cfg.LastWarpEndpoint = best.Endpoint
		_ = saveConfig(cfg)

		warpWatchMu.Lock()
		warpFailCount = 0
		warpAlertedEP = ""
		warpWatchMu.Unlock()

		ui(func() {
			onlineReady = true
			onlineNeedsRefresh = false
			pausedNotice = false
			sessionLatencyMs = best.RTT.Milliseconds()
		})
		return nil
	})
}

func startOnlineSession() {
	if !isAdmin() {
		exe, err := os.Executable()
		if err != nil {
			alert(err.Error())
			return
		}
		r, _, _ := procShellExecuteW.Call(
			mainHwnd,
			uintptr(unsafe.Pointer(u16("runas"))),
			uintptr(unsafe.Pointer(u16(exe))),
			uintptr(unsafe.Pointer(u16("--start-online"))),
			0,
			swShow,
		)
		if r <= 32 {
			ui(func() {
				statusBadgeText = "Permission needed"
				statusLevel = "error"
				panelTitleText = "Administrator access was not granted"
				panelDescText = "Approve the prompt to start the online connection, or choose Run locally."
				refresh()
			})
			return
		}
		quit()
		return
	}

	job("Connecting...", "Starting online route...", "Preparing your encrypted route and verifying services.", "Connecting...", func(ctx context.Context) error {
		stopForce()

		id, _, ok := loadCachedWarpIdentity()
		if !ok {
			cfg := loadConfig()
			cfg.LastWarpEndpoint = ""
			_ = saveConfig(cfg)
			ui(func() {
				onlineReady = false
				onlineNeedsRefresh = true
			})
			return errors.New("Online profile missing. Connect to mobile hotspot once, click Setup online, then switch back to Wi-Fi.")
		}

		cfg := loadConfig()
		ep := cfg.LastWarpEndpoint
		var rtt time.Duration
		wok := false
		if ep != "" {
			rtt, wok = checkWarpEndpoint(ctx, ep, id.PrivateKey)
		}
		if !wok {
			endpoints, err := scanAllWarpEndpoints(ctx, id.PrivateKey)
			if err != nil || len(endpoints) == 0 {
				stopOnlineTunnel()
				clearedEP := ep
				cfg.LastWarpEndpoint = ""
				_ = saveConfig(cfg)
				ui(func() {
					onlineReady = false
					onlineNeedsRefresh = true
					promptOnlineSetupAgain(clearedEP)
				})
				return errors.New("No open online route found on this network right now. Click Setup online (use mobile hotspot once if blocked on Wi-Fi).")
			}
			best := endpoints[0]
			ep = best.Endpoint
			rtt = best.RTT
			cfg.LastWarpEndpoint = ep
			_ = saveConfig(cfg)
		}

		confPath, err := writeAmneziaWGConfig(id, ep)
		if err != nil {
			return err
		}

		if err := startOnlineTunnelFromFile(ctx, confPath); err != nil {
			stopOnlineTunnel()
			return err
		}

		results := checkAccess(ctx)
		lat := measureLocalLatencyMs(ctx)
		if lat <= 0 {
			lat = rtt.Milliseconds()
		}
		svc := computeServices(results, true)
		ui(func() {
			onlineReady = true
			onlineNeedsRefresh = false
			pausedNotice = false
			sessionConnected = true
			sessionStartedAt = time.Now()
			sessionLatencyMs = lat
			serviceOK = svc
			uiView = viewDashboard
		})
		return nil
	})
}

func probeEndpointBestRTT(ctx context.Context, ep, privKey string) (time.Duration, bool) {
	if strings.TrimSpace(ep) == "" {
		return 0, false
	}
	var best time.Duration
	okAny := false
	for i := 0; i < 3; i++ {
		if ctx.Err() != nil {
			break
		}
		if rtt, ok := probeWarpEndpoint(ctx, ep, privKey); ok {
			if !okAny || rtt < best {
				best = rtt
			}
			okAny = true
		}
	}
	return best, okAny
}

func switchOnlineRoute() {
	if jobBusy() || !sessionConnected || connMode != modeOnline {
		return
	}
	if sessionLatencyMs > 0 && sessionLatencyMs < 100 {
		if !confirm(fmt.Sprintf("You're already on a good route (%d ms).\n\nDo you want to scan all routes again?", sessionLatencyMs)) {
			return
		}
	}
	prevLat := sessionLatencyMs
	job("Switching...", "Finding the fastest route...", "Scanning all routes and comparing against current route.", "Switching...", func(ctx context.Context) error {
		id, _, ok := loadCachedWarpIdentity()
		if !ok {
			return errors.New("Online profile missing. Connect to mobile hotspot once, click Setup online, then switch back to Wi-Fi.")
		}

		cfg := loadConfig()
		currentEP := cfg.LastWarpEndpoint

		stopOnlineTunnel()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}

		endpoints, err := scanAllWarpEndpoints(ctx, id.PrivateKey)
		currentRTT, currentOK := probeEndpointBestRTT(ctx, currentEP, id.PrivateKey)

		var chosenEP string
		var chosenRTT time.Duration
		stayedOnCurrent := false

		if err == nil && len(endpoints) > 0 {
			best := endpoints[0]
			if currentOK && (best.Endpoint == currentEP || best.RTT >= currentRTT) {
				chosenEP = currentEP
				chosenRTT = currentRTT
				stayedOnCurrent = true
			} else {
				chosenEP = best.Endpoint
				chosenRTT = best.RTT
			}
		} else if currentOK {
			chosenEP = currentEP
			chosenRTT = currentRTT
			stayedOnCurrent = true
		} else {
			ui(func() {
				sessionConnected = false
				uiView = viewConnect
				onlineReady = false
				onlineNeedsRefresh = true
			})
			return errors.New("No open online route found on this network right now.")
		}

		confPath, err := writeAmneziaWGConfig(id, chosenEP)
		if err != nil {
			return err
		}
		cfg.LastWarpEndpoint = chosenEP
		_ = saveConfig(cfg)

		if err := startOnlineTunnelFromFile(ctx, confPath); err != nil {
			stopOnlineTunnel()
			ui(func() {
				sessionConnected = false
				uiView = viewConnect
			})
			return err
		}

		results := checkAccess(ctx)
		lat := measureLocalLatencyMs(ctx)
		if lat <= 0 {
			lat = chosenRTT.Milliseconds()
		}

		if !stayedOnCurrent && currentOK && currentEP != "" && prevLat > 0 && lat > prevLat+10 {
			stopOnlineTunnel()
			if rbPath, rerr := writeAmneziaWGConfig(id, currentEP); rerr == nil {
				cfg.LastWarpEndpoint = currentEP
				_ = saveConfig(cfg)
				if serr := startOnlineTunnelFromFile(ctx, rbPath); serr == nil {
					results = checkAccess(ctx)
					lat = measureLocalLatencyMs(ctx)
					if lat <= 0 {
						lat = currentRTT.Milliseconds()
					}
					stayedOnCurrent = true
				}
			}
		}

		warpWatchMu.Lock()
		warpFailCount = 0
		warpAlertedEP = ""
		warpWatchMu.Unlock()

		svc := computeServices(results, true)
		ui(func() {
			onlineReady = true
			onlineNeedsRefresh = false
			pausedNotice = false
			sessionConnected = true
			sessionLatencyMs = lat
			serviceOK = svc
			uiView = viewDashboard
			refresh()
		})
		if stayedOnCurrent {
			time.AfterFunc(120*time.Millisecond, func() {
				ui(func() {
					alert(fmt.Sprintf("You're already on the fastest route (%d ms).", lat))
				})
			})
		}
		return nil
	})
}

func disconnectSession(switchModeTo int) {
	if jobBusy() {
		return
	}
	wasRunning := running() || onlineTunnelActive()
	if wasRunning {
		job("Disconnecting...", "Stopping connection...", "Restoring direct network routing.", "Disconnecting...", func(ctx context.Context) error {
			stopForce()
			stopOnlineTunnel()
			ui(func() {
				sessionConnected = false
				uiView = viewConnect
				if switchModeTo >= 0 {
					connMode = switchModeTo
					pausedNotice = false
				} else {
					pausedNotice = true
				}
			})
			return nil
		})
		return
	}
	sessionConnected = false
	uiView = viewConnect
	if switchModeTo >= 0 {
		connMode = switchModeTo
		pausedNotice = false
	} else {
		pausedNotice = true
	}
	refresh()
}

func promptOnlineSetupAgain(ep string) {
	if quitting.Load() {
		return
	}
	warpWatchMu.Lock()
	already := warpAlertedEP == ep && ep != ""
	warpAlertedEP = ep
	warpWatchMu.Unlock()
	if already {
		return
	}

	stopOnlineTunnel()

	cfg := loadConfig()
	if cfg.LastWarpEndpoint != "" {
		cfg.LastWarpEndpoint = ""
		_ = saveConfig(cfg)
	}
	onlineReady = false
	onlineNeedsRefresh = true
	if sessionConnected && connMode == modeOnline {
		sessionConnected = false
		uiView = viewConnect
	}
	connMode = modeOnline
	syncIdleCopy()
	refresh()

	show()
	if confirm("Your online route expired or stopped responding and was cleared.\n\nTo refresh your route:\n1. Click Yes to run Setup online now.\n2. If setup is blocked on this Wi-Fi, connect to your mobile hotspot once, click Setup online, then switch back to Wi-Fi.\n3. Press Start website access to reconnect.") {
		runOnlineSetup()
	}
}

func action(id int) {
	switch id {
	case idBtnModeLocal:
		if jobBusy() {
			return
		}
		if uiView == viewDashboard && sessionConnected {
			if connMode != modeLocal {
				disconnectSession(modeLocal)
			}
			return
		}
		connMode = modeLocal
		pausedNotice = false
		refresh()

	case idBtnModeOnline:
		if jobBusy() {
			return
		}
		if uiView == viewDashboard && sessionConnected {
			if connMode != modeOnline {
				disconnectSession(modeOnline)
			}
			return
		}
		connMode = modeOnline
		pausedNotice = false
		refresh()

	case idBtnPrimary:
		if !licensed || jobBusy() || sessionConnected {
			return
		}
		if connMode == modeLocal {
			startLocalSession()
		} else if !onlineReady {
			runOnlineSetup()
		} else {
			startOnlineSession()
		}

	case idBtnActivate:
		if licensed || licenseActivating {
			return
		}
		n, _, _ := procGetWindowTextLengthW.Call(editLicense)
		buf := make([]uint16, n+2)
		_, _, _ = procGetWindowTextW.Call(editLicense, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		rawKey := strings.TrimSpace(syscall.UTF16ToString(buf))
		if _, ok := normalizeLicenseKey(rawKey); !ok {
			licenseErrText = "Enter a valid key (PSLP-XXXX-XXXX-XXXX-XXXX)."
			refresh()
			return
		}
		licenseActivating = true
		licenseErrText = ""
		refresh()
		go func(k string) {
			device := windowsDeviceFingerprint()
			token, payload, err := activateLicenseOnline(appCtx, k, "windows", device)
			ui(func() {
				licenseActivating = false
				if err != nil {
					licenseErrText = err.Error()
					refresh()
					return
				}
				if saveErr := saveLicenseToken(token); saveErr != nil {
					licenseErrText = "Activated, but could not save license locally."
					refresh()
					return
				}
				licensed = true
				licenseKeyMasked = payload.Key
				licenseErrText = ""
				uiView = viewConnect
				syncIdleCopy()
				refresh()
			})
		}(rawKey)

	case idBtnGetKey:
		_, _, _ = procShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("https://packetslip.pages.dev/#pricing"))), 0, 0, swShow)

	case idBtnDisconnect, idMenuDisconnect:
		if sessionConnected {
			disconnectSession(-1)
		}

	case idBtnSwitchRoute:
		if sessionConnected && connMode == modeOnline {
			switchOnlineRoute()
		}

	case idBtnDetails:
		detailsExpanded = !detailsExpanded
		refresh()

	case idBtnQuit, idMenuQuit:
		quit()

	case idMenuOpen:
		show()

	case idMenuHide:
		hide()

	case idMenuCheck:
		if jobBusy() {
			return
		}
		job("Checking...", "Checking connection health...", "Testing service reachability.", "Checking...", func(ctx context.Context) error {
			results := checkAccess(ctx)
			okCount, _, _ := accessSummary(results)
			svc := computeServices(results, connMode == modeOnline && onlineReady)
			lat := measureLocalLatencyMs(ctx)
			ui(func() {
				serviceOK = svc
				if lat > 0 {
					sessionLatencyMs = lat
				}
				if !sessionConnected {
					panelTitleText = fmt.Sprintf("%d of %d checks passed", okCount, len(results))
					panelDescText = "Ready to connect whenever you need."
				}
			})
			return nil
		})

	case idMenuFlushDNS:
		if confirm("Flush Windows DNS resolver cache?") {
			job("Refreshing...", "Refreshing DNS cache...", "Clearing cached name lookups.", "Refreshing...", func(ctx context.Context) error {
				_, err := command(ctx, "ipconfig.exe", "/flushdns")
				return err
			})
		}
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
	if sessionConnected {
		_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuDisconnect, uintptr(unsafe.Pointer(u16("Disconnect"))))
	}
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuCheck, uintptr(unsafe.Pointer(u16("Check connection"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, idMenuFlushDNS, uintptr(unsafe.Pointer(u16("Flush DNS cache"))))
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

func fillSolidRect(hdc uintptr, rc rect, col uintptr) {
	br, _, _ := procCreateSolidBrush.Call(col)
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), br)
	_, _, _ = procDeleteObject.Call(br)
}

func drawRoundBox(hdc uintptr, rc rect, radius int32, fillCol, borderCol uintptr) {
	br, _, _ := procCreateSolidBrush.Call(fillCol)
	pen, _, _ := procCreatePen.Call(0, 1, borderCol)
	oldBr, _, _ := procSelectObject.Call(hdc, br)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	_, _, _ = procRoundRect.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom), uintptr(radius), uintptr(radius))
	_, _, _ = procSelectObject.Call(hdc, oldBr)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(br)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawHLine(hdc uintptr, x1, y, x2 int32, col uintptr) {
	pen, _, _ := procCreatePen.Call(0, 1, col)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	_, _, _ = procMoveToEx.Call(hdc, uintptr(x1), uintptr(y), 0)
	_, _, _ = procLineTo.Call(hdc, uintptr(x2), uintptr(y))
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawDot(hdc uintptr, cx, cy, r int32, col uintptr) {
	br, _, _ := procCreateSolidBrush.Call(col)
	pen, _, _ := procCreatePen.Call(0, 1, col)
	oldBr, _, _ := procSelectObject.Call(hdc, br)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	_, _, _ = procEllipse.Call(hdc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r), uintptr(cy+r))
	_, _, _ = procSelectObject.Call(hdc, oldBr)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(br)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawTextRect(hdc uintptr, text string, rc rect, font, col, flags uintptr) {
	if text == "" {
		return
	}
	_, _, _ = procSetBkMode.Call(hdc, transparentBk)
	_, _, _ = procSetTextColor.Call(hdc, col)
	oldFont, _, _ := procSelectObject.Call(hdc, font)
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(u16(text))), uintptr(^uint32(0)), uintptr(unsafe.Pointer(&rc)), flags|dtNoPrefix)
	if oldFont != 0 {
		_, _, _ = procSelectObject.Call(hdc, oldFont)
	}
}

func drawShieldGlyph(hdc uintptr, cx, cy, size int32, col uintptr) {
	w := size / 2
	h := size / 2
	pts := [5]point{
		{X: cx, Y: cy - h},
		{X: cx + w, Y: cy - h/2},
		{X: cx + (w*3)/4, Y: cy + h/3},
		{X: cx, Y: cy + h},
		{X: cx - (w*3)/4, Y: cy + h/3},
	}
	// Full symmetric 6-point shield
	shield := [6]point{
		pts[0],
		pts[1],
		pts[2],
		pts[3],
		pts[4],
		{X: cx - w, Y: cy - h/2},
	}
	br, _, _ := procCreateSolidBrush.Call(col)
	pen, _, _ := procCreatePen.Call(0, 1, col)
	oldBr, _, _ := procSelectObject.Call(hdc, br)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	_, _, _ = procPolygon.Call(hdc, uintptr(unsafe.Pointer(&shield[0])), uintptr(len(shield)))
	_, _, _ = procSelectObject.Call(hdc, oldBr)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(br)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawGlobeGlyph(hdc uintptr, cx, cy, r int32, col uintptr) {
	pen, _, _ := procCreatePen.Call(0, uintptr(dp(2)), col)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	nullBr, _, _ := procGetStockObject.Call(5) // NULL_BRUSH
	oldBr, _, _ := procSelectObject.Call(hdc, nullBr)

	_, _, _ = procEllipse.Call(hdc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r), uintptr(cy+r))
	_, _, _ = procEllipse.Call(hdc, uintptr(cx-r/2), uintptr(cy-r), uintptr(cx+r/2), uintptr(cy+r))
	_, _, _ = procMoveToEx.Call(hdc, uintptr(cx-r), uintptr(cy), 0)
	_, _, _ = procLineTo.Call(hdc, uintptr(cx+r), uintptr(cy))

	_, _, _ = procSelectObject.Call(hdc, oldBr)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawStatusBadge(hdc uintptr, rightEdge, centerY int32) {
	pillW := dp(136)
	pillH := dp(26)
	rc := rect{Left: rightEdge - pillW, Top: centerY - pillH/2, Right: rightEdge, Bottom: centerY + pillH/2}

	var bg, bdr, dot, txt uintptr
	switch statusLevel {
	case "connected":
		bg, bdr, dot, txt = colGreenBg, colGreenBg, colGreenDot, colGreenTxt
	case "busy":
		bg, bdr, dot, txt = colSurfHigh, colBlue, colPrimary, colPrimary
	case "error":
		bg, bdr, dot, txt = colErrBg, colErrBg, colErrDot, colErrTxt
	default:
		bg, bdr, dot, txt = colSurfHigh, colBorder, colOutline, colSubtext
	}

	drawRoundBox(hdc, rc, pillH, bg, bdr)
	drawDot(hdc, rc.Left+dp(14), centerY, dp(4), dot)
	txtRc := rect{Left: rc.Left + dp(24), Top: rc.Top, Right: rc.Right - dp(10), Bottom: rc.Bottom}
	drawTextRect(hdc, statusBadgeText, txtRc, hFontLabel, txt, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
}

func formatSessionDuration() string {
	if !sessionConnected || sessionStartedAt.IsZero() {
		return "00:00:00"
	}
	secs := int(time.Since(sessionStartedAt).Seconds())
	if secs < 0 {
		secs = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d", secs/3600, (secs%3600)/60, secs%60)
}

func latencyLabel() string {
	if sessionLatencyMs <= 0 {
		return "-- ms"
	}
	return fmt.Sprintf("%d ms", sessionLatencyMs)
}

func drawDetailsDrawer(hdc uintptr, margin, topY, contentW int32) {
	drawerRc := rect{Left: margin, Top: topY, Right: margin + contentW, Bottom: topY + dp(72)}
	drawRoundBox(hdc, drawerRc, dp(10), colSurfLowest, colBorder)

	colW := (contentW - dp(32)) / 3
	x0 := margin + dp(16)

	var l1, v1, l2, v2, l3, v3 string
	if uiView == viewDashboard {
		l1 = "Routing"
		if connMode == modeOnline {
			v1 = "Cloud-assisted"
		} else {
			v1 = "On-device local"
		}
		l2 = "Health check"
		v2 = "Passed"
		l3 = "Background"
		v3 = "Tray ready"
	} else {
		l1 = "Mode"
		if connMode == modeOnline {
			v1 = "Setup online"
		} else {
			v1 = "Run locally"
		}
		l2 = "Response"
		v2 = latencyLabel()
		l3 = "Protection"
		if jobBusy() {
			v3 = "Preparing"
		} else if connMode == modeOnline && onlineReady {
			v3 = "Ready"
		} else {
			v3 = "Standby"
		}
	}

	cols := [3][2]string{{l1, v1}, {l2, v2}, {l3, v3}}
	for i := 0; i < 3; i++ {
		cx := x0 + int32(i)*colW
		drawTextRect(hdc, cols[i][0], rect{Left: cx, Top: topY + dp(14), Right: cx + colW - dp(8), Bottom: topY + dp(32)}, hFontLabel, colOutline, dtLeft|dtSingleLine)
		font := hFontSmall
		if uiView == viewConnect && i == 1 {
			font = hFontMono
		}
		drawTextRect(hdc, cols[i][1], rect{Left: cx, Top: topY + dp(36), Right: cx + colW - dp(8), Bottom: topY + dp(56)}, font, colText, dtLeft|dtSingleLine|dtEndEllipsis)
	}
}

func paintScene(hdc uintptr, cw, ch int32) {
	fillSolidRect(hdc, rect{Left: 0, Top: 0, Right: cw, Bottom: ch}, colSurf)

	margin := dp(24)
	contentW := cw - margin*2
	headerH := dp(56)

	// Header bar
	fillSolidRect(hdc, rect{Left: 0, Top: 0, Right: cw, Bottom: headerH}, colSurfLow)
	drawHLine(hdc, 0, headerH-1, cw, colBorder)

	if appIconHeader != 0 {
		_, _, _ = procDrawIconEx.Call(hdc, uintptr(margin), uintptr(dp(14)), appIconHeader, uintptr(dp(28)), uintptr(dp(28)), 0, 0, diNormal)
	} else {
		logoRc := rect{Left: margin, Top: dp(14), Right: margin + dp(28), Bottom: dp(42)}
		drawRoundBox(hdc, logoRc, dp(7), colBlue, colBlue)
		drawShieldGlyph(hdc, margin+dp(14), dp(28), dp(14), colOnBlue)
	}
	drawTextRect(hdc, "PacketSlip", rect{Left: margin + dp(38), Top: dp(14), Right: margin + dp(180), Bottom: dp(42)}, hFontTitle, colText, dtLeft|dtVCenter|dtSingleLine)
	drawStatusBadge(hdc, cw-margin, dp(28))

	if uiView == viewActivate {
		drawTextRect(hdc, "Activate PacketSlip", rect{Left: margin, Top: dp(76), Right: cw - margin, Bottom: dp(112)}, hFontDisplay, colText, dtLeft|dtSingleLine)
		drawTextRect(hdc, "Enter your license key to unlock this Windows PC. Each key covers 1 Windows PC and 1 Android device.", rect{Left: margin, Top: dp(116), Right: cw - margin, Bottom: dp(156)}, hFontBody, colSubtext, dtLeft|dtWordBreak)

		drawTextRect(hdc, "License key (PSLP-XXXX-XXXX-XXXX-XXXX)", rect{Left: margin, Top: dp(164), Right: cw - margin, Bottom: dp(182)}, hFontLabel, colSubtext, dtLeft|dtSingleLine)
		inputBox := rect{Left: margin, Top: dp(186), Right: cw - margin, Bottom: dp(226)}
		var bdr uintptr = colBorder
		if licenseErrText != "" {
			bdr = colErrDot
		}
		drawRoundBox(hdc, inputBox, dp(10), colSurfLowest, bdr)

		if licenseErrText != "" {
			drawTextRect(hdc, licenseErrText, rect{Left: margin, Top: dp(231), Right: cw - margin, Bottom: dp(250)}, hFontSmall, colErrTxt, dtLeft|dtSingleLine|dtEndEllipsis)
		} else {
			drawTextRect(hdc, "Verified once online; subsequent launches work offline.", rect{Left: margin, Top: dp(231), Right: cw - margin, Bottom: dp(250)}, hFontSmall, colOutline, dtLeft|dtSingleLine|dtEndEllipsis)
		}
		return
	}

	if uiView == viewDashboard {
		// Active hero
		shieldRc := rect{Left: margin, Top: dp(76), Right: margin + dp(48), Bottom: dp(124)}
		drawRoundBox(hdc, shieldRc, dp(10), colGreenBg, colGreenBg)
		drawShieldGlyph(hdc, margin+dp(24), dp(100), dp(22), colGreenTxt)

		drawTextRect(hdc, "Your connection is active", rect{Left: margin + dp(62), Top: dp(74), Right: cw - margin - dp(144), Bottom: dp(102)}, hFontHeadline, colText, dtLeft|dtSingleLine|dtEndEllipsis)
		subMsg := "Running locally on your device. Everyday apps and websites are ready."
		if connMode == modeOnline {
			subMsg = "Online route active. Discord, games, and websites are ready."
		}
		drawTextRect(hdc, subMsg, rect{Left: margin + dp(62), Top: dp(104), Right: cw - margin - dp(144), Bottom: dp(128)}, hFontSmall, colSubtext, dtLeft|dtSingleLine|dtEndEllipsis)

		// Routing mode card
		modeCard := rect{Left: margin, Top: dp(148), Right: cw - margin, Bottom: dp(204)}
		drawRoundBox(hdc, modeCard, dp(12), colSurfLow, colBorder)
		drawTextRect(hdc, "Routing mode", rect{Left: margin + dp(14), Top: dp(156), Right: margin + dp(250), Bottom: dp(176)}, hFontTitle, colText, dtLeft|dtSingleLine)
		modeHint := "Private on-device routing"
		if connMode == modeOnline {
			modeHint = "Cloud-assisted routing for games & chat"
		}
		drawTextRect(hdc, modeHint, rect{Left: margin + dp(14), Top: dp(178), Right: margin + dp(270), Bottom: dp(196)}, hFontSmall, colSubtext, dtLeft|dtSingleLine|dtEndEllipsis)

		segTrackW := dp(262)
		segTrack := rect{Left: cw - margin - dp(10) - segTrackW, Top: dp(154), Right: cw - margin - dp(10), Bottom: dp(198)}
		drawRoundBox(hdc, segTrack, dp(9), colSurfLowest, colBorder)

		// 3 Metric cards
		gap := dp(12)
		cardW := (contentW - gap*2) / 3
		activeSvc := 0
		for _, ok := range serviceOK {
			if ok {
				activeSvc++
			}
		}

		type metricSpec struct {
			label, val, note string
			mono             bool
		}
		protVal := "Active"
		if connMode == modeOnline {
			protVal = "Encrypted"
		}
		metrics := [3]metricSpec{
			{label: "Session time", val: formatSessionDuration(), note: "Steady connection", mono: true},
			{label: "Response speed", val: latencyLabel(), note: "Fast and responsive", mono: true},
			{label: "Protection", val: protVal, note: fmt.Sprintf("%d of 4 services active", activeSvc), mono: false},
		}
		for i, m := range metrics {
			mx := margin + int32(i)*(cardW+gap)
			mrc := rect{Left: mx, Top: dp(220), Right: mx + cardW, Bottom: dp(304)}
			drawRoundBox(hdc, mrc, dp(10), colSurfLow, colBorder)
			drawTextRect(hdc, m.label, rect{Left: mx + dp(14), Top: dp(230), Right: mx + cardW - dp(12), Bottom: dp(246)}, hFontLabel, colOutline, dtLeft|dtSingleLine)
			vf := hFontTitleLg
			if m.mono {
				vf = hFontMonoLg
			}
			drawTextRect(hdc, m.val, rect{Left: mx + dp(14), Top: dp(250), Right: mx + cardW - dp(12), Bottom: dp(278)}, vf, colText, dtLeft|dtSingleLine)
			drawTextRect(hdc, m.note, rect{Left: mx + dp(14), Top: dp(280), Right: mx + cardW - dp(12), Bottom: dp(296)}, hFontSmall, colSubtext, dtLeft|dtSingleLine)
		}

		// Covered apps & services
		drawTextRect(hdc, "Covered apps & services", rect{Left: margin, Top: dp(320), Right: margin + dp(300), Bottom: dp(338)}, hFontLabel, colSubtext, dtLeft|dtSingleLine)
		drawTextRect(hdc, fmt.Sprintf("%d active", activeSvc), rect{Left: cw - margin - dp(100), Top: dp(320), Right: cw - margin, Bottom: dp(338)}, hFontLabel, colOutline, dtRight|dtSingleLine)

		svcNames := [4][2]string{
			{"Steam", "Game store & downloads"},
			{"Reddit", "Communities & feeds"},
			{"Discord", "Voice channels & chat"},
			{"Games", "Multiplayer & launchers"},
		}
		svcW := (contentW - gap) / 2
		svcH := dp(58)
		for i := 0; i < 4; i++ {
			colIdx := int32(i % 2)
			rowIdx := int32(i / 2)
			sx := margin + colIdx*(svcW+gap)
			sy := dp(344) + rowIdx*(svcH+dp(10))
			src := rect{Left: sx, Top: sy, Right: sx + svcW, Bottom: sy + svcH}
			drawRoundBox(hdc, src, dp(10), colSurfHigh, colBorder)

			drawTextRect(hdc, svcNames[i][0], rect{Left: sx + dp(14), Top: sy + dp(10), Right: sx + svcW - dp(84), Bottom: sy + dp(30)}, hFontTitle, colText, dtLeft|dtSingleLine)
			drawTextRect(hdc, svcNames[i][1], rect{Left: sx + dp(14), Top: sy + dp(31), Right: sx + svcW - dp(84), Bottom: sy + dp(49)}, hFontSmall, colSubtext, dtLeft|dtSingleLine)

			pillRc := rect{Left: sx + svcW - dp(74), Top: sy + dp(17), Right: sx + svcW - dp(12), Bottom: sy + dp(41)}
			if serviceOK[i] {
				drawRoundBox(hdc, pillRc, dp(24), colGreenBg, colGreenBg)
				drawTextRect(hdc, "Active", pillRc, hFontLabel, colGreenTxt, dtCenter|dtVCenter|dtSingleLine)
			} else {
				drawRoundBox(hdc, pillRc, dp(24), colSurfLow, colBorder)
				drawTextRect(hdc, "Standby", pillRc, hFontLabel, colOutline, dtCenter|dtVCenter|dtSingleLine)
			}
		}

		extra := dashboardExtraH()
		if connMode == modeLocal {
			drawDot(hdc, margin+dp(6), dp(488), dp(3), colPrimary)
			drawTextRect(hdc, "Use Setup online for active access across all apps & games", rect{Left: margin + dp(16), Top: dp(478), Right: cw - margin, Bottom: dp(498)}, hFontSmall, colSubtext, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		}

		// Footer divider & hint
		drawHLine(hdc, margin, dp(482)+extra, cw-margin, colBorder)
		if !(connMode == modeOnline && sessionConnected) {
			drawTextRect(hdc, "Close hides to tray · Quit exits completely", rect{Left: margin + dp(160), Top: dp(496) + extra, Right: cw - margin - dp(104), Bottom: dp(522) + extra}, hFontSmall, colOutline, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis)
		}

		if detailsExpanded {
			drawDetailsDrawer(hdc, margin, dp(544)+extra, contentW)
		}
		return
	}

	// View 1: Connect screen
	drawTextRect(hdc, "Everyday access, simplified", rect{Left: margin, Top: dp(74), Right: cw - margin, Bottom: dp(112)}, hFontDisplay, colText, dtLeft|dtSingleLine)
	drawTextRect(hdc, "Pick how you want to connect for Steam, Reddit, Discord, and games - no technical setup needed.", rect{Left: margin, Top: dp(114), Right: cw - margin, Bottom: dp(154)}, hFontBody, colSubtext, dtLeft|dtWordBreak)

	// Status panel
	panelRc := rect{Left: margin, Top: dp(166), Right: cw - margin, Bottom: dp(240)}
	drawRoundBox(hdc, panelRc, dp(12), colSurfLow, colBorder)

	iconWrapRc := rect{Left: margin + dp(16), Top: dp(181), Right: margin + dp(60), Bottom: dp(225)}
	var iconWrapBg uintptr = colSurfHigh
	var iconCol uintptr = colPrimary
	if statusLevel == "error" {
		iconWrapBg = colErrBg
		iconCol = colErrTxt
	} else if connMode == modeOnline && onlineReady && !jobBusy() {
		iconWrapBg = colGreenBg
		iconCol = colGreenTxt
	}
	drawRoundBox(hdc, iconWrapRc, dp(10), iconWrapBg, iconWrapBg)
	drawGlobeGlyph(hdc, margin+dp(38), dp(203), dp(11), iconCol)

	drawTextRect(hdc, panelTitleText, rect{Left: margin + dp(74), Top: dp(179), Right: cw - margin - dp(14), Bottom: dp(201)}, hFontTitle, colText, dtLeft|dtSingleLine|dtEndEllipsis)
	drawTextRect(hdc, panelDescText, rect{Left: margin + dp(74), Top: dp(202), Right: cw - margin - dp(14), Bottom: dp(234)}, hFontSmall, colSubtext, dtLeft|dtWordBreak)

	// Segmented mode heading + hint
	drawTextRect(hdc, "Connection mode", rect{Left: margin, Top: dp(256), Right: margin + dp(180), Bottom: dp(276)}, hFontLabel, colSubtext, dtLeft|dtSingleLine)
	modeHint := "Private on-device routing"
	if connMode == modeOnline {
		modeHint = "Cloud-assisted routing for games & chat"
	}
	drawTextRect(hdc, modeHint, rect{Left: margin + dp(180), Top: dp(256), Right: cw - margin, Bottom: dp(276)}, hFontSmall, colOutline, dtRight|dtSingleLine)

	segTrackRc := rect{Left: margin, Top: dp(282), Right: cw - margin, Bottom: dp(334)}
	drawRoundBox(hdc, segTrackRc, dp(12), colSurfLow, colBorder)

	drawTextRect(hdc, "Close hides to tray", rect{Left: margin + dp(160), Top: dp(421), Right: cw - margin - dp(104), Bottom: dp(445)}, hFontSmall, colOutline, dtRight|dtVCenter|dtSingleLine)

	if detailsExpanded {
		drawDetailsDrawer(hdc, margin, dp(466), contentW)
	}
}

func drawButton(dis *drawItemStruct) {
	if dis == nil || dis.Hdc == 0 {
		return
	}
	hdc := dis.Hdc
	rc := dis.RcItem

	pressed := dis.ItemState&odsSelected != 0
	disabled := dis.ItemState&odsDisabled != 0

	var trackBg, bgCol, bdrCol, txtCol uintptr
	radius := dp(10)

	switch dis.CtlID {
	case idBtnModeLocal, idBtnModeOnline:
		isLocalBtn := dis.CtlID == idBtnModeLocal
		active := (isLocalBtn && connMode == modeLocal) || (!isLocalBtn && connMode == modeOnline)
		if uiView == viewDashboard {
			trackBg = colSurfLowest
			radius = dp(7)
		} else {
			trackBg = colSurfLow
			radius = dp(9)
		}
		if active {
			bgCol, bdrCol, txtCol = colSurfHighest, colBorder, colText
		} else {
			bgCol, bdrCol, txtCol = trackBg, trackBg, colSubtext
		}
		if pressed && !active {
			bgCol, txtCol = colSurfHigh, colText
		}
		if disabled {
			txtCol = colOutline
		}
	case idBtnPrimary, idBtnActivate:
		trackBg = colSurf
		bgCol, bdrCol, txtCol = colBlue, colBlue, colOnBlue
		if pressed {
			bgCol, bdrCol = colBluePr, colBluePr
		}
		if disabled {
			bgCol, bdrCol, txtCol = colBlueDis, colBlueDis, colSubtext
		}
	case idBtnDisconnect, idBtnSwitchRoute, idBtnGetKey:
		trackBg = colSurf
		bgCol, bdrCol, txtCol = colSurfHigh, colBorder, colText
		if dis.CtlID == idBtnSwitchRoute {
			txtCol = colBlue
		}
		if pressed {
			bgCol = colSurfHighest
		}
		if disabled {
			bgCol, bdrCol, txtCol = colSurfLow, colBorder, colOutline
		}
	case idBtnDetails:
		trackBg = colSurf
		radius = dp(7)
		bgCol, bdrCol, txtCol = colSurf, colSurf, colSubtext
		if pressed {
			bgCol, bdrCol, txtCol = colSurfHigh, colBorder, colText
		}
	case idBtnQuit:
		trackBg = colSurf
		bgCol, bdrCol, txtCol = colErrBg, colErrBg, colErrTxt
		if pressed {
			bgCol, bdrCol = colErrPr, colErrPr
		}
	default:
		trackBg = colSurf
		bgCol, bdrCol, txtCol = colSurfHigh, colBorder, colText
	}

	fillSolidRect(hdc, rc, trackBg)
	drawRoundBox(hdc, rc, radius, bgCol, bdrCol)

	n, _, _ := procGetWindowTextLengthW.Call(dis.HwndItem)
	buf := make([]uint16, n+2)
	_, _, _ = procGetWindowTextW.Call(dis.HwndItem, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))

	_, _, _ = procSetBkMode.Call(hdc, transparentBk)
	_, _, _ = procSetTextColor.Call(hdc, txtCol)
	font := hFontBtn
	if dis.CtlID == idBtnDetails || dis.CtlID == idBtnSwitchRoute || (uiView == viewDashboard && (dis.CtlID == idBtnModeLocal || dis.CtlID == idBtnModeOnline)) {
		font = hFontLabel
	}
	oldFont, _, _ := procSelectObject.Call(hdc, font)
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&buf[0])), uintptr(^uint32(0)), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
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

	case wmCtlColorEdit:
		_, _, _ = procSetTextColor.Call(wParam, colText)
		_, _, _ = procSetBkColor.Call(wParam, colSurfLowest)
		return brushSurfLowest

	case wmDrawItem:
		if lParam != 0 {
			drawButton((*drawItemStruct)(unsafe.Pointer(lParam)))
			return 1
		}

	case wmDpiChanged:
		newDpi := int32(wParam & 0xFFFF)
		if newDpi >= 96 {
			dpi = newDpi
		}
		refresh()
		return 0

	case wmEraseBkgnd:
		return 1

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			var crc rect
			_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&crc)))
			cw, ch := crc.Right, crc.Bottom
			if cw > 0 && ch > 0 {
				memDC, _, _ := procCreateCompatibleDC.Call(hdc)
				memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(cw), uintptr(ch))
				if memDC != 0 && memBmp != 0 {
					oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
					paintScene(memDC, cw, ch)
					_, _, _ = procBitBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), memDC, 0, 0, srcCopy)
					_, _, _ = procSelectObject.Call(memDC, oldBmp)
					_, _, _ = procDeleteObject.Call(memBmp)
					_, _, _ = procDeleteDC.Call(memDC)
				} else {
					paintScene(hdc, cw, ch)
				}
			}
			_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmTimer:
		if wParam == timerIDSession && sessionConnected && !quitting.Load() {
			invalidateMain()
		}
		if wParam == timerIDCompat && running() {
			go func() {
				procs, err := names(appCtx)
				if err != nil {
					return
				}
				if bad, _ := incompatible(appCtx, procs); bad != "" {
					stopForce()
					ui(func() {
						sessionConnected = false
						uiView = viewConnect
						pausedNotice = true
						statusBadgeText = "Paused"
						statusLevel = "error"
						panelTitleText = "Stopped for game compatibility"
						panelDescText = bad + " is running. Use Setup online or close it before starting local routing."
						refresh()
					})
				}
			}()
		}
		return 0

	case wmClose:
		if !quitting.Load() {
			if !trayAdded.Load() {
				trayAdd()
			}
			if trayAdded.Load() {
				hide()
				return 0
			}
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		trayDelete()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func childBtn(text string, id uintptr, font uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16("BUTTON"))),
		uintptr(unsafe.Pointer(u16(text))),
		uintptr(wsChild|wsVisible|bsOwnerDraw|wsTabStop),
		0, 0, 10, 10,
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

	startImmediately := false
	startOnlineImmediately := false
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--start":
			startImmediately = true
		case "--start-online":
			startOnlineImmediately = true
		}
	}

	if !startImmediately && !startOnlineImmediately {
		existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(u16(winClassName))), 0)
		if existing != 0 {
			_, _, _ = procShowWindow.Call(existing, swRestore)
			_, _, _ = procShowWindow.Call(existing, swShow)
			_, _, _ = procSetForegroundWindow.Call(existing)
			return
		}
	}

	_ = appDataDir()
	if _, _, ok := loadCachedWarpIdentity(); ok {
		onlineReady = true
	}

	if payload, ok := loadVerifiedLicense("windows", windowsDeviceFingerprint()); ok {
		licensed = true
		licenseKeyMasked = payload.Key
		uiView = viewConnect
	} else {
		licensed = false
		uiView = viewActivate
	}

	hInst, _, _ = procGetModuleHandleW.Call(0)
	bigSz, _, _ := procGetSystemMetrics.Call(smCxIcon)
	if bigSz == 0 {
		bigSz = uintptr(dp(32))
	}
	smSz, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if smSz == 0 {
		smSz = uintptr(dp(16))
	}
	appIconBig = createAppIcon(int32(bigSz))
	appIconSmall = createAppIcon(int32(smSz))
	appIconHeader = createAppIcon(dp(28))

	fallbackIcon, _, _ := procLoadIconW.Call(0, idiApp)
	if appIconBig == 0 {
		appIconBig = fallbackIcon
	}
	if appIconSmall == 0 {
		appIconSmall = fallbackIcon
	}

	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	wmMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	wmTaskbarCrt = uint32(wmMsg)

	brushSurf, _, _ = procCreateSolidBrush.Call(colSurf)
	brushSurfLowest, _, _ = procCreateSolidBrush.Call(colSurfLowest)

	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(wnd)
	wc.HInstance = hInst
	wc.HIcon = appIconBig
	wc.HCursor = hCursor
	wc.HbrBackground = brushSurf
	wc.LpszClassName = u16(winClassName)
	wc.HIconSm = appIconSmall

	if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		alert("Could not register window")
		return
	}

	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChildren | wsVisible)
	cwInit, chInit := desiredClientSize()
	wr := rect{Left: 0, Top: 0, Right: cwInit, Bottom: chInit}
	adjustRectForDpi(&wr, style)

	mainHwnd, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16(winClassName))),
		uintptr(unsafe.Pointer(u16(winTitle))),
		uintptr(style),
		cwUseDefault, cwUseDefault, uintptr(wr.Right-wr.Left), uintptr(wr.Bottom-wr.Top),
		0, 0, hInst, 0,
	)
	if mainHwnd == 0 {
		alert("Could not create window")
		return
	}

	_, _, _ = procSendMessageW.Call(mainHwnd, wmSetIcon, iconBig, appIconBig)
	_, _, _ = procSendMessageW.Call(mainHwnd, wmSetIcon, iconSmall, appIconSmall)

	dark := uint32(1)
	corner := uint32(dwmwcpRound)
	caption := uint32(colSurfLow)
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
	hFontDisplay = mkFont(28, 600, "Segoe UI")
	hFontHeadline = mkFont(22, 600, "Segoe UI")
	hFontTitleLg = mkFont(19, 600, "Segoe UI")
	hFontTitle = mkFont(15, 600, "Segoe UI")
	hFontBtn = mkFont(15, 600, "Segoe UI")
	hFontBody = mkFont(14, 400, "Segoe UI")
	hFontSmall = mkFont(12, 400, "Segoe UI")
	hFontLabel = mkFont(12, 600, "Segoe UI")
	hFontMono = mkFont(12, 400, "Consolas")
	hFontMonoLg = mkFont(19, 600, "Consolas")
	if hFontBody == 0 {
		hFontBody, _, _ = procGetStockObject.Call(17)
	}
	for _, fp := range []*uintptr{&hFontDisplay, &hFontHeadline, &hFontTitleLg, &hFontTitle, &hFontBtn, &hFontSmall, &hFontLabel, &hFontMono, &hFontMonoLg} {
		if *fp == 0 {
			*fp = hFontBody
		}
	}

	btnModeLocal = childBtn("Run locally", idBtnModeLocal, hFontBtn)
	btnModeOnline = childBtn("Setup online", idBtnModeOnline, hFontBtn)
	btnPrimary = childBtn("Start website access", idBtnPrimary, hFontBtn)
	btnDisconnect = childBtn("Disconnect", idBtnDisconnect, hFontBtn)
	btnDetails = childBtn("Connection details", idBtnDetails, hFontLabel)
	btnSwitchRoute = childBtn("Switch to faster route", idBtnSwitchRoute, hFontLabel)
	btnQuit = childBtn("Quit", idBtnQuit, hFontBtn)

	editLicense, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16("EDIT"))),
		uintptr(unsafe.Pointer(u16(""))),
		uintptr(wsChild|wsTabStop|esAutoHScroll|esUppercase),
		0, 0, 100, 28,
		mainHwnd, uintptr(idEditLicense), hInst, 0,
	)
	_, _, _ = procSendMessageW.Call(editLicense, wmSetFont, hFontMono, 1)
	_, _, _ = procSendMessageW.Call(editLicense, emSetLimitTxt, 32, 0)
	btnActivate = childBtn("Activate PacketSlip", idBtnActivate, hFontBtn)
	btnGetKey = childBtn("Get a key", idBtnGetKey, hFontLabel)

	trayAdd()
	syncIdleCopy()
	refresh()

	_, _, _ = procSetTimer.Call(mainHwnd, timerIDCompat, 3000, 0)
	_, _, _ = procSetTimer.Call(mainHwnd, timerIDSession, 1000, 0)

	if licensed && startImmediately {
		connMode = modeLocal
		startLocalSession()
	} else if licensed && startOnlineImmediately {
		connMode = modeOnline
		refresh()
		if onlineReady {
			startOnlineSession()
		}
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
	stopOnlineTunnel()
	os.Exit(0)
}
