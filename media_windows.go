package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func mediaLoop() {
	for {
		if e := runMedia(); e != nil {
			update(Media{Message: "Windows media service unavailable: " + e.Error()})
		}
		time.Sleep(3 * time.Second)
	}
}
func runMedia() error {
	p := filepath.Join(profile, "media.ps1")
	b, _ := assets.ReadFile("windows.ps1")
	if e := os.WriteFile(p, b, 0600); e != nil {
		return e
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(exe, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", p)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
	lines := make(chan []byte, 1)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(out)
		s.Buffer(make([]byte, 65536), 8*1024*1024)
		for s.Scan() {
			b := append([]byte(nil), s.Bytes()...)
			select {
			case lines <- b:
			case <-time.After(15 * time.Second):
				return
			}
		}
	}()
	tick := time.NewTimer(mediaReadInterval(mediaQuiet.Load()))
	defer tick.Stop()
	var previous Media
	responseTimeout := time.NewTimer(time.Hour)
	responseTimeout.Stop()
	defer responseTimeout.Stop()
	a := Action{Cmd: "read"}
	for {
		b, _ := json.Marshal(a)
		if _, e = in.Write(append(b, '\n')); e != nil {
			return e
		}
		responseTimeout.Reset(20 * time.Second)
		select {
		case line, ok := <-lines:
			if !responseTimeout.Stop() {
				select {
				case <-responseTimeout.C:
				default:
				}
			}
			if !ok {
				return fmt.Errorf("media helper exited")
			}
			var packet mediaPacket
			if e = json.Unmarshal(line, &packet); e != nil {
				return fmt.Errorf("invalid media response")
			}
			previous = unpackMedia(packet, previous)
			updateAt(previous, packetTime(packet.SampledAtMS, time.Now()))
		case <-responseTimeout.C:
			return fmt.Errorf("media helper timed out")
		}
		// Reset only on visibility changes or a consumed poll, not on commands.
		select {
		case a = <-calls:
		case <-mediaWake:
			if !tick.Stop() {
				select {
				case <-tick.C:
				default:
				}
			}
			tick.Reset(mediaReadInterval(mediaQuiet.Load()))
			a = Action{Cmd: "read"}
		case <-tick.C:
			tick.Reset(mediaReadInterval(mediaQuiet.Load()))
			a = Action{Cmd: "read"}
		}
	}
}

// A dedicated audio helper is independent of WinRT media/thumbnail reads.
func volumeLoop() {
	for {
		for mediaQuiet.Load() {
			<-volumeWake
		}
		if e := runVolume(); e != nil {
			time.Sleep(time.Second)
		}
	}
}
func runVolume() error {
	p := filepath.Join(profile, "volume.ps1")
	b, _ := assets.ReadFile("windows.ps1")
	if e := os.WriteFile(p, b, 0600); e != nil {
		return e
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(exe, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", p, "-VolumeOnly")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
	replies := make(chan bool, 1)
	go func() {
		defer close(replies)
		s := bufio.NewScanner(out)
		for s.Scan() {
			select {
			case replies <- true:
			case <-time.After(10 * time.Second):
				return
			}
		}
	}()
	idle := time.NewTimer(time.Hour)
	idle.Stop()
	defer idle.Stop()
	var idleC <-chan time.Time
	resetIdle := func() {
		if !idle.Stop() {
			select {
			case <-idle.C:
			default:
			}
		}
		idleC = nil
		if mediaQuiet.Load() {
			idle.Reset(30 * time.Second)
			idleC = idle.C
		}
	}
	resetIdle()
	ackTimeout := time.NewTimer(time.Hour)
	ackTimeout.Stop()
	defer ackTimeout.Stop()
	for {
		var a Action
		select {
		case <-volumeWake:
			resetIdle()
			continue
		case <-idleC:
			if mediaQuiet.Load() {
				return nil
			}
			resetIdle()
			continue
		case a = <-volumeCalls:
		}
		b, _ := json.Marshal(a)
		if _, e = in.Write(append(b, '\n')); e != nil {
			return e
		}
		ackTimeout.Reset(8 * time.Second)
		select {
		case _, ok := <-replies:
			if !ackTimeout.Stop() {
				select {
				case <-ackTimeout.C:
				default:
				}
			}
			if !ok {
				return fmt.Errorf("audio helper exited")
			}
		case <-ackTimeout.C:
			return fmt.Errorf("audio helper timed out")
		}
		resetIdle()
	}
}
