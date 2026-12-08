// Package tray implements a pure-Go Win32 system tray icon and context menu synchronized with gateway state.
package tray

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"airlock/internal/state"
	"golang.org/x/sys/windows"
)

const (
	wmUser          = 0x0400
	wmTrayCallback  = wmUser + 1
	wmUpdateTray    = wmUser + 2
	wmQuitTray      = wmUser + 3
	wmCommand       = 0x0111
	wmDestroy       = 0x0002
	wmNull          = 0x0000
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	cmdShowWindow    = 1001
	cmdOpenAG        = 1002
	cmdOpenBrowser   = 1003
	cmdConnect       = 1004
	cmdDisconnect    = 1005
	cmdQuit          = 1006
)

var (
	modUser32                  = windows.NewLazySystemDLL("user32.dll")
	modShell32                 = windows.NewLazySystemDLL("shell32.dll")
	modKernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW       = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow          = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW         = modUser32.NewProc("DefWindowProcW")
	procGetMessageW            = modUser32.NewProc("GetMessageW")
	procTranslateMessage       = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW       = modUser32.NewProc("DispatchMessageW")
	procPostMessageW           = modUser32.NewProc("PostMessageW")
	procPostQuitMessage        = modUser32.NewProc("PostQuitMessage")
	procCreateIconFromResource = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon            = modUser32.NewProc("DestroyIcon")
	procCreatePopupMenu        = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW            = modUser32.NewProc("AppendMenuW")
	procDestroyMenu            = modUser32.NewProc("DestroyMenu")
	procTrackPopupMenu         = modUser32.NewProc("TrackPopupMenu")
	procGetCursorPos           = modUser32.NewProc("GetCursorPos")
	procSetForegroundWindow    = modUser32.NewProc("SetForegroundWindow")
	procShellNotifyIconW       = modShell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type point struct {
	X int32
	Y int32
}

type msgStruct struct {
	HWnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             windows.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     windows.Handle
}

// Icons provides embedded .ico bytes for each tray status color.
type Icons struct {
	Idle  []byte
	Green []byte
	Amber []byte
	Red   []byte
}

// Handlers defines user action callbacks invoked from tray clicks and menu items.
type Handlers struct {
	OnShowWindow        func()
	OnLaunchAntigravity func()
	OnLaunchBrowser     func()
	OnConnect           func()
	OnDisconnect        func()
	OnRequestQuit       func()
}

// Tray manages a pure-Go Win32 system tray icon and context menu.
type Tray struct {
	icons    Icons
	handlers Handlers

	mu             sync.Mutex
	hwnd           windows.Handle
	status         state.Status
	tip            string
	activeAppLabel string
	lang           string
	hIcons         map[string]windows.Handle
	stopped        bool
	readyCh        chan error
	doneCh         chan struct{}
}

// Start launches the Win32 tray message loop on a dedicated OS thread.
func Start(icons Icons, handlers Handlers) (*Tray, error) {
	t := &Tray{
		icons:          icons,
		handlers:       handlers,
		status:         state.StatusIdle,
		tip:            "Airlock — 未连接",
		activeAppLabel: "Antigravity",
		lang:           "zh-CN",
		hIcons:         make(map[string]windows.Handle),
		readyCh:        make(chan error, 1),
		doneCh:         make(chan struct{}),
	}

	go t.runThread()
	if err := <-t.readyCh; err != nil {
		return nil, err
	}
	return t, nil
}

// SetLanguage updates the language used for tray context menu items.
func (t *Tray) SetLanguage(lang string) {
	normalized := "zh-CN"
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		normalized = "en"
	}
	t.mu.Lock()
	t.lang = normalized
	t.mu.Unlock()
}

// SetActiveAppLabel updates the primary launch action label in the tray context menu.
func (t *Tray) SetActiveAppLabel(name string) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		clean = "受控应用"
	}
	t.mu.Lock()
	t.activeAppLabel = clean
	t.mu.Unlock()
}

// SetState updates the tray icon color and tooltip text asynchronously.
func (t *Tray) SetState(s state.Status, tip string) {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.status = s
	if tip != "" {
		t.tip = tip
	}
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), wmUpdateTray, 0, 0)
	}
}

// Stop removes the tray icon and terminates the Win32 message thread.
func (t *Tray) Stop() {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), wmQuitTray, 0, 0)
	}
	<-t.doneCh
}

func (t *Tray) runThread() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.doneCh)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("AirlockTrayMessageWindow")

	t.loadAllIcons()
	defer t.destroyAllIcons()

	wndProc := windows.NewCallback(t.wndProc)
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   wndProc,
		HInstance:     windows.Handle(hInst),
		LpszClassName: className,
	}
	atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		t.readyCh <- fmt.Errorf("RegisterClassExW failed: %w", regErr)
		return
	}

	hwndRaw, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwndRaw == 0 {
		t.readyCh <- fmt.Errorf("CreateWindowExW failed: %w", createErr)
		return
	}
	hwnd := windows.Handle(hwndRaw)

	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	t.notifyIcon(nimAdd, hwnd)
	t.readyCh <- nil

	var m msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	t.notifyIcon(nimDelete, hwnd)
}

func (t *Tray) wndProc(hwnd windows.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmUpdateTray:
		t.notifyIcon(nimModify, hwnd)
		return 0
	case wmQuitTray:
		procDestroyWindow.Call(uintptr(hwnd))
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			if t.handlers.OnShowWindow != nil {
				go t.handlers.OnShowWindow()
			}
		case wmRButtonUp:
			t.showContextMenu(hwnd)
		}
		return 0
	case wmCommand:
		cmdID := uint32(wParam & 0xFFFF)
		switch cmdID {
		case cmdShowWindow:
			if t.handlers.OnShowWindow != nil {
				go t.handlers.OnShowWindow()
			}
		case cmdOpenAG:
			if t.handlers.OnLaunchAntigravity != nil {
				go t.handlers.OnLaunchAntigravity()
			}
		case cmdOpenBrowser:
			if t.handlers.OnLaunchBrowser != nil {
				go t.handlers.OnLaunchBrowser()
			}
		case cmdConnect:
			if t.handlers.OnConnect != nil {
				go t.handlers.OnConnect()
			}
		case cmdDisconnect:
			if t.handlers.OnDisconnect != nil {
				go t.handlers.OnDisconnect()
			}
		case cmdQuit:
			if t.handlers.OnRequestQuit != nil {
				go t.handlers.OnRequestQuit()
			}
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func (t *Tray) showContextMenu(hwnd windows.Handle) {
	hMenuRaw, _, _ := procCreatePopupMenu.Call()
	if hMenuRaw == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenuRaw)

	t.mu.Lock()
	curStatus := t.status
	appLabel := t.activeAppLabel
	isEN := t.lang == "en"
	t.mu.Unlock()
	if strings.TrimSpace(appLabel) == "" {
		appLabel = "Antigravity"
	}
	if isEN {
		appLabel = translateTrayAppLabel(appLabel)
	}

	canLaunch := curStatus == state.StatusReady || curStatus == state.StatusRunning
	canDisconnect := curStatus == state.StatusReady || curStatus == state.StatusRunning || curStatus == state.StatusChecking || curStatus == state.StatusConnecting

	showLabel := "显示 Airlock 主面板"
	openAppLabel := fmt.Sprintf("打开 %s", appLabel)
	openBrowserLabel := "打开隔离登录浏览器"
	connectLabel := "连接并检查专线"
	if curStatus == state.StatusFrozen {
		connectLabel = "重新连接通道"
	}
	disconnectLabel := "断开通道（保留保护）"
	quitLabel := "安全退出 Airlock"
	if isEN {
		showLabel = "Show Airlock"
		openAppLabel = fmt.Sprintf("Open %s", appLabel)
		openBrowserLabel = "Open isolated browser"
		connectLabel = "Connect and check"
		if curStatus == state.StatusFrozen {
			connectLabel = "Reconnect channels"
		}
		disconnectLabel = "Disconnect channels (keep protection)"
		quitLabel = "Safe exit Airlock"
	}

	appendMenuItem(hMenuRaw, mfString, cmdShowWindow, showLabel)
	appendMenuItem(hMenuRaw, mfSeparator, 0, "")

	agFlags := uint32(mfString)
	if !canLaunch {
		agFlags |= mfGrayed
	}
	appendMenuItem(hMenuRaw, agFlags, cmdOpenAG, openAppLabel)
	appendMenuItem(hMenuRaw, agFlags, cmdOpenBrowser, openBrowserLabel)
	appendMenuItem(hMenuRaw, mfSeparator, 0, "")

	appendMenuItem(hMenuRaw, mfString, cmdConnect, connectLabel)

	discFlags := uint32(mfString)
	if !canDisconnect {
		discFlags |= mfGrayed
	}
	appendMenuItem(hMenuRaw, discFlags, cmdDisconnect, disconnectLabel)
	appendMenuItem(hMenuRaw, mfSeparator, 0, "")
	appendMenuItem(hMenuRaw, mfString, cmdQuit, quitLabel)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(uintptr(hwnd))
	procTrackPopupMenu.Call(
		hMenuRaw,
		tpmRightButton|tpmBottomAlign,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		uintptr(hwnd),
		0,
	)
	procPostMessageW.Call(uintptr(hwnd), wmNull, 0, 0)
}

func appendMenuItem(menu uintptr, flags uint32, id uint32, label string) {
	if flags&mfSeparator != 0 {
		procAppendMenuW.Call(menu, uintptr(flags), 0, 0)
		return
	}
	ptr, _ := windows.UTF16PtrFromString(label)
	procAppendMenuW.Call(menu, uintptr(flags), uintptr(id), uintptr(unsafe.Pointer(ptr)))
}

func (t *Tray) notifyIcon(action uint32, hwnd windows.Handle) {
	t.mu.Lock()
	curStatus := t.status
	tip := t.tip
	hIcon := t.iconForStatusLocked(curStatus)
	t.mu.Unlock()

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = hIcon
	copyUTF16Fixed(&nid.SzTip, tip)

	procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) iconForStatusLocked(s state.Status) windows.Handle {
	key := "idle"
	switch s {
	case state.StatusReady, state.StatusRunning:
		key = "green"
	case state.StatusConnecting, state.StatusChecking, state.StatusFrozen:
		key = "amber"
	case state.StatusError:
		key = "red"
	}
	if h := t.hIcons[key]; h != 0 {
		return h
	}
	return t.hIcons["idle"]
}

func (t *Tray) loadAllIcons() {
	rawMap := map[string][]byte{
		"idle":  t.icons.Idle,
		"green": t.icons.Green,
		"amber": t.icons.Amber,
		"red":   t.icons.Red,
	}
	for k, data := range rawMap {
		if h, err := createIconFromICOBytes(data); err == nil {
			t.hIcons[k] = h
		}
	}
}

func (t *Tray) destroyAllIcons() {
	for _, h := range t.hIcons {
		if h != 0 {
			procDestroyIcon.Call(uintptr(h))
		}
	}
	t.hIcons = nil
}

func createIconFromICOBytes(ico []byte) (windows.Handle, error) {
	// ICO header: 6 bytes, ICONDIRENTRY: 16 bytes
	if len(ico) < 22 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		return 0, errors.New("invalid ICO payload")
	}
	count := binary.LittleEndian.Uint16(ico[4:6])
	if count == 0 {
		return 0, errors.New("empty ICO directory")
	}
	sizeInRes := binary.LittleEndian.Uint32(ico[14:18])
	offset := binary.LittleEndian.Uint32(ico[18:22])
	if int(offset+sizeInRes) > len(ico) || sizeInRes == 0 {
		return 0, errors.New("corrupt ICO entry bounds")
	}
	r1, _, err := procCreateIconFromResource.Call(
		uintptr(unsafe.Pointer(&ico[offset])),
		uintptr(sizeInRes),
		1, // fIcon = TRUE
		0x00030000,
		32,
		32,
		0,
	)
	if r1 == 0 {
		return 0, err
	}
	return windows.Handle(r1), nil
}

func copyUTF16Fixed(dst *[128]uint16, s string) {
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst[:], encoded)
	dst[len(encoded)] = 0
}

func translateTrayAppLabel(label string) string {
	switch label {
	case "受控应用":
		return "Managed app"
	case "Codex 桌面端":
		return "Codex Desktop"
	case "通用隔离终端":
		return "Isolated terminal"
	default:
		return label
	}
}
