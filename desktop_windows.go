package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var enum = u.NewProc("EnumWindows")
var textlen = u.NewProc("GetWindowTextLengthW")
var gettext = u.NewProc("GetWindowTextW")
var visible = u.NewProc("IsWindowVisible")
var foreground = u.NewProc("GetForegroundWindow")
var zoom = u.NewProc("IsZoomed")
var iconic = u.NewProc("IsIconic")
var show = u.NewProc("ShowWindow")
var pos = u.NewProc("SetWindowPos")
var getrect = u.NewProc("GetWindowRect")
var monitor = u.NewProc("MonitorFromWindow")
var info = u.NewProc("GetMonitorInfoW")
var classname = u.NewProc("GetClassNameW")
var msg = u.NewProc("MessageBoxW")

type rect struct{ L, T, R, B int32 }
type minfo struct {
	Size      uint32
	Mon, Work rect
	Flags     uint32
}

func fatal(e error) {
	a, _ := syscall.UTF16PtrFromString(e.Error())
	b, _ := syscall.UTF16PtrFromString("MusicBar")
	msg.Call(0, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 16)
}
func windowTitle(h uintptr) string {
	n, _, _ := textlen.Call(h)
	if n == 0 || n > 1024 {
		return ""
	}
	b := make([]uint16, n+1)
	gettext.Call(h, uintptr(unsafe.Pointer(&b[0])), n+1)
	return syscall.UTF16ToString(b)
}
func findWindow() uintptr {
	var result uintptr
	cb := syscall.NewCallback(func(h, lp uintptr) uintptr {
		v, _, _ := visible.Call(h)
		if v != 0 && windowTitle(h) == "MusicBar" {
			result = h
			return 0
		}
		return 1
	})
	enum.Call(cb, 0)
	return result
}
func bounds(h uintptr) (minfo, bool) {
	m, _, _ := monitor.Call(h, 2)
	if m == 0 {
		return minfo{}, false
	}
	v := minfo{Size: uint32(unsafe.Sizeof(minfo{}))}
	ok, _, _ := info.Call(m, uintptr(unsafe.Pointer(&v)))
	return v, ok != 0
}
func blocker(h uintptr) (bool, bool) {
	if h == 0 {
		return false, false
	}
	b := make([]uint16, 128)
	classname.Call(h, uintptr(unsafe.Pointer(&b[0])), 128)
	c := syscall.UTF16ToString(b)
	if c == "Progman" || c == "WorkerW" || strings.Contains(c, "TrayWnd") {
		return false, false
	}
	var r rect
	ok, _, _ := getrect.Call(h, uintptr(unsafe.Pointer(&r)))
	v, good := bounds(h)
	full := ok != 0 && good && r.L <= v.Mon.L+3 && r.T <= v.Mon.T+3 && r.R >= v.Mon.R-3 && r.B >= v.Mon.B-3
	z, _, _ := zoom.Call(h)
	return full, z != 0
}
func place(h uintptr, p Prefs, initial bool) {
	after := ^uintptr(0)
	if !p.Topmost {
		after = ^uintptr(1)
	}
	flags := uintptr(0x10 | 0x1)
	x, y := int32(0), int32(0)
	if initial {
		var r rect
		getrect.Call(h, uintptr(unsafe.Pointer(&r)))
		if v, ok := bounds(h); ok {
			x = v.Work.L + (v.Work.R-v.Work.L-(r.R-r.L))/2
			y = v.Work.B - (r.B - r.T) - 8
		} else {
			flags |= 2
		}
	} else {
		flags |= 2
	}
	pos.Call(h, after, uintptr(x), uintptr(y), 0, 0, flags)
}
func desktopLoop() {
	var h uintptr
	for i := 0; i < 80 && h == 0; i++ {
		time.Sleep(250 * time.Millisecond)
		h = findWindow()
	}
	if h == 0 {
		return
	}
	p := currentPrefs()
	place(h, p, true)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case c := <-winCalls:
			if c == "minimize" {
				show.Call(h, 6)
			}
		case <-tick.C:
			if min, _, _ := iconic.Call(h); min == 0 {
				place(h, currentPrefs(), false)
			}
		}
	}
}
