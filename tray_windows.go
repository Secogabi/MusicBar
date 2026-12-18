package main

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const trayMessage = 0x8001
const activateMessage = 0x8002

var taskbarCreated uint32
var trayReady bool
var spotifyPresence presenceState
var lastPresenceCheck time.Time
var hiddenToTray bool
var hideAfterAnimation bool
var shutdownRequested bool

// NOTIFYICONDATAW (Windows 10/11, 64-bit and 32-bit layout via Go alignment).
type notifyIconData struct {
	Size                uint32
	H                   uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}

func trayData() notifyIconData {
	n := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), H: wH, ID: 1, Flags: 1 | 2 | 4, Callback: trayMessage, Icon: iconHandle}
	copy(n.Tip[:], syscall.StringToUTF16("MusicBar — Spotify monitor"))
	return n
}
func addTray() bool {
	n := trayData()
	r, _, _ := shell.NewProc("Shell_NotifyIconW").Call(0, uintptr(unsafe.Pointer(&n)))
	trayReady = r != 0
	return trayReady
}
func deleteTray() {
	n := trayData()
	shell.NewProc("Shell_NotifyIconW").Call(2, uintptr(unsafe.Pointer(&n)))
	trayReady = false
}

// Toolhelp enumeration is local, does not require admin or launch subprocesses.
type processEntry struct {
	Size, Usage, PID        uint32
	Heap                    uintptr
	Module, Threads, Parent uint32
	Priority                int32
	Flags                   uint32
	Exe                     [260]uint16
}

func spotifyRunning() (bool, bool) {
	if demo {
		return true, true
	}
	h, _, _ := k32.NewProc("CreateToolhelp32Snapshot").Call(2, 0)
	if h == ^uintptr(0) || h == 0 {
		return false, false
	}
	defer k32.NewProc("CloseHandle").Call(h)
	e := processEntry{Size: uint32(unsafe.Sizeof(processEntry{}))}
	first, _, _ := k32.NewProc("Process32FirstW").Call(h, uintptr(unsafe.Pointer(&e)))
	if first == 0 {
		return false, false
	}
	next := k32.NewProc("Process32NextW")
	for {
		if strings.EqualFold(syscall.UTF16ToString(e.Exe[:]), "Spotify.exe") {
			return true, true
		}
		r, _, err := next.Call(h, uintptr(unsafe.Pointer(&e)))
		if r == 0 {
			return false, err == syscall.Errno(18)
		}
	}
}
func saveNativePosition() {
	if wH == 0 || hiddenToTray || up("IsIconic", wH) != 0 || up("IsWindowVisible", wH) == 0 {
		return
	}
	var r rect
	if ok, _, _ := getrect.Call(wH, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	x, y := r.L+dp(playerX()), r.T
	mu.Lock()
	defer mu.Unlock()
	if !prefs.HasPosition || prefs.WindowX != x || prefs.WindowY != y {
		prefs.HasPosition = true
		prefs.WindowX = x
		prefs.WindowY = y
		savePrefs()
	}
}
func restoreNativePosition(p Prefs, x, y int32) (int32, int32) {
	if p.HasPosition {
		x, y = p.WindowX-dp(playerX()), p.WindowY
	}
	r := rect{x, y, x + dp(totalWidth()), y + dp(windowHeight)}
	mon := up("MonitorFromRect", uintptr(unsafe.Pointer(&r)), 2)
	mi := minfo{Size: uint32(unsafe.Sizeof(minfo{}))}
	if mon != 0 && up("GetMonitorInfoW", mon, uintptr(unsafe.Pointer(&mi))) != 0 {
		return clampOrigin(x, y, dp(totalWidth()), dp(windowHeight), mi.Work.L, mi.Work.T, mi.Work.R, mi.Work.B)
	}
	return x, y
}
func hideNativeTray(animated bool) {
	if hiddenToTray {
		return
	}
	if !trayReady {
		minimizeNative()
		return
	}
	saveNativePosition()
	stopLyrics()
	if animated && up("IsIconic", wH) == 0 && currentPrefs().Animation && up("IsWindowVisible", wH) != 0 {
		hideAfterAnimation = true
		if closingAt.IsZero() {
			closingAt = time.Now()
		}
		repaint()
		return
	}
	finishTrayHide()
}
func finishTrayHide() {
	hiddenToTray = true
	hideAfterAnimation = false
	closingAt = time.Time{}
	up("ShowWindow", wH, 0)
	releaseFrameSurfaces()
	setMediaQuiet(true)
	nativeTimer(1000) // low-frequency wakeups while hidden
}
func showNativeTray() {
	if !hiddenToTray && up("IsIconic", wH) == 0 && up("IsWindowVisible", wH) != 0 && closingAt.IsZero() {
		raiseNative()
		return
	}
	hiddenToTray = false
	hideAfterAnimation = false
	closingAt = time.Time{}
	if up("IsIconic", wH) != 0 {
		up("ShowWindow", wH, 9)
	}
	applyNative(currentPrefs(), true)
	shownAt = time.Now()
	up("ShowWindow", wH, 4) // show without activation
	setMediaQuiet(false)
	nativeTimer(16)
	raiseNative()
	repaint()
	up("UpdateWindow", wH)
}
func toggleTrayWidget() {
	if hiddenToTray || up("IsIconic", wH) != 0 || up("IsWindowVisible", wH) == 0 || !closingAt.IsZero() {
		showNativeTray()
	} else {
		hideNativeTray(true)
	}
}
func pollSpotifyPresence() {
	if time.Since(lastPresenceCheck) < time.Second {
		return
	}
	lastPresenceCheck = time.Now()
	if !trayReady {
		if !addTray() {
			return
		}
	}
	if r, ok := spotifyRunning(); ok {
		switch spotifyPresence.observe(r) {
		case presenceShow:
			showNativeTray()
		case presenceHide:
			hideNativeTray(true)
		}
	}
}

var advapi = syscall.NewLazyDLL("advapi32.dll")

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func startupCommand() string {
	e, err := os.Executable()
	if err != nil {
		return ""
	}
	return `"` + e + `"`
}
func startupEnabled() bool {
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(runKey), 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	var typ, n uint32
	buf := make([]uint16, 32768)
	n = uint32(len(buf) * 2)
	if syscall.RegQueryValueEx(key, wide("MusicBar"), nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil || typ != syscall.REG_SZ {
		return false
	}
	return strings.EqualFold(syscall.UTF16ToString(buf), startupCommand())
}
func setStartup(on bool) bool {
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(runKey), 0, syscall.KEY_SET_VALUE, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	if !on {
		r, _, _ := advapi.NewProc("RegDeleteValueW").Call(uintptr(key), ptr(wide("MusicBar")))
		return r == 0 || r == 2
	}
	cmd := startupCommand()
	if cmd == "" {
		return false
	}
	data := syscall.StringToUTF16(cmd)
	r, _, _ := advapi.NewProc("RegSetValueExW").Call(uintptr(key), ptr(wide("MusicBar")), 0, 1, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return r == 0
}
func trayMenu() {
	menu := up("CreatePopupMenu")
	if menu == 0 {
		return
	}
	defer up("DestroyMenu", menu)
	add := func(id uintptr, s string, flags uintptr) { up("AppendMenuW", menu, flags, id, ptr(wide(s))) }
	add(1, "Show MusicBar", 0)
	add(2, "Hide to tray", 0)
	flags := uintptr(0)
	if startupEnabled() {
		flags = 8
	}
	add(3, "Start with Windows", flags)
	up("AppendMenuW", menu, 0x800, 0, 0)
	add(4, "Exit MusicBar", 0)
	var p point
	up("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	up("SetForegroundWindow", wH)
	popupOpen = true
	r := up("TrackPopupMenu", menu, 0x100|2, uintptr(p.X), uintptr(p.Y), 0, wH, 0)
	popupOpen = false
	up("PostMessageW", wH, 0, 0, 0)
	switch r {
	case 1:
		showNativeTray()
	case 2:
		hideNativeTray(true)
	case 3:
		if !setStartup(!startupEnabled()) {
			up("MessageBoxW", wH, ptr(wide("Could not update Windows startup settings.")), ptr(wide("MusicBar")), 0x30)
		}
	case 4:
		exitNative()
	}
}
func exitNative() {
	shutdownRequested = true
	saveNativePosition()
	up("DestroyWindow", wH)
}
