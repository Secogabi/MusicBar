package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func fatal(e error) {
	fmt.Fprintln(os.Stderr, e)
	if p, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command(p, "--error", "--text="+e.Error()).Run()
	}
}
func activeWindow() string {
	s, _ := runCmd("xprop", "-root", "_NET_ACTIVE_WINDOW")
	f := strings.Fields(s)
	if len(f) > 0 {
		return f[len(f)-1]
	}
	return ""
}
func minimizeLinux(id string) {
	if _, e := exec.LookPath("xdotool"); e == nil {
		if _, e = runCmd("xdotool", "windowminimize", id); e == nil {
			return
		}
	}
	runCmd("wmctrl", "-ir", id, "-b", "add,hidden")
}
func positionLinux(id string) { positionLinuxWidth(id, 430) }
func positionLinuxWidth(id string, width int) {
	s, _ := runCmd("xprop", "-root", "_NET_WORKAREA")
	i := strings.Index(s, "=")
	if i < 0 {
		return
	}
	f := strings.Split(s[i+1:], ",")
	if len(f) < 4 {
		return
	}
	v := make([]int, 4)
	for j := range v {
		n, e := strconv.Atoi(strings.TrimSpace(f[j]))
		if e != nil {
			return
		}
		v[j] = n
	}
	x := v[0] + (v[2]-width)/2
	y := v[1] + v[3] - 200 - 12
	if x < v[0] {
		x = v[0]
	}
	if y < v[1] {
		y = v[1]
	}
	runCmd("wmctrl", "-ir", id, "-e", fmt.Sprintf("0,%d,%d,%d,200", x, y, width))
}
func desktopLoop() {
	if os.Getenv("DISPLAY") == "" {
		return
	}
	if _, e := exec.LookPath("wmctrl"); e != nil {
		return
	}
	id := ""
	for i := 0; i < 40 && id == ""; i++ {
		s, _ := runCmd("wmctrl", "-l")
		for _, line := range strings.Split(s, "\n") {
			if strings.HasSuffix(strings.TrimSpace(line), " MusicBar") {
				id = strings.Fields(line)[0]
				break
			}
		}
		if id == "" {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if id == "" {
		return
	}
	runCmd("xprop", "-id", id, "-f", "_MOTIF_WM_HINTS", "32c", "-set", "_MOTIF_WM_HINTS", "2, 0, 0, 0, 0")
	positionLinux(id)
	runCmd("wmctrl", "-ir", id, "-b", "add,above")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case c := <-winCalls:
			if c == "minimize" {
				minimizeLinux(id)
			} else if c == "lyrics-open" {
				positionLinuxWidth(id, 760)
			} else if c == "lyrics-close" {
				positionLinuxWidth(id, 430)
			}
		case <-tick.C:
			st, e := runCmd("xprop", "-id", id, "_NET_WM_STATE")
			if e != nil {
				return
			}
			if !strings.Contains(st, "_NET_WM_STATE_HIDDEN") && !strings.Contains(st, "_NET_WM_STATE_ABOVE") {
				runCmd("wmctrl", "-ir", id, "-b", "add,above")
			}
		}
	}
}

func nativeDesktop() {}
