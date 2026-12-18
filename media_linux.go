package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func runCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, name, args...).Output()
	return strings.TrimSpace(string(b)), e
}

var qre = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

func quotes(s string) []string {
	var out []string
	for _, m := range qre.FindAllStringSubmatch(s, -1) {
		v, e := strconv.Unquote(m[0])
		if e != nil {
			v = m[1]
		}
		out = append(out, v)
	}
	return out
}
func bus(service, method string, args ...string) (string, error) {
	p := []string{"--session", "--print-reply", "--reply-timeout=1200", "--dest=" + service, "/org/mpris/MediaPlayer2", method}
	return runCmd("dbus-send", append(p, args...)...)
}
func prop(s, key string) (string, error) {
	return bus(s, "org.freedesktop.DBus.Properties.Get", "string:org.mpris.MediaPlayer2.Player", "string:"+key)
}
func number(s string) float64 {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[len(fields)-1], 64)
	return v
}
func player() string {
	b, _ := runCmd("dbus-send", "--session", "--print-reply", "--reply-timeout=1200", "--dest=org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames")
	s := ""
	for _, v := range quotes(b) {
		if strings.HasPrefix(v, "org.mpris.MediaPlayer2.") {
			if strings.Contains(strings.ToLower(v), "spotify") {
				return v
			}
			if s == "" {
				s = v
			}
		}
	}
	return s
}
func metadata(s string) map[string]string {
	out := map[string]string{}
	key := ""
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		q := quotes(line)
		if strings.HasPrefix(line, "string \"") && len(q) > 0 && (strings.HasPrefix(q[0], "xesam:") || strings.HasPrefix(q[0], "mpris:")) {
			key = q[0]
			continue
		}
		if key == "" {
			continue
		}
		if len(q) > 0 {
			out[key] = q[0]
			key = ""
		} else if strings.Contains(line, "int64") {
			out[key] = fmt.Sprint(number(line))
			key = ""
		}
	}
	return out
}

var artKey, artData string

func art(u string) string {
	if u == artKey {
		return artData
	}
	artKey = u
	artData = ""
	if strings.HasPrefix(u, "https://") {
		artData = u
		return artData
	}
	if !strings.HasPrefix(u, "file://") {
		return ""
	}
	p, e := url.Parse(u)
	if e != nil || p.Host != "" {
		return ""
	}
	path := filepath.Clean(p.Path)
	st, e := os.Stat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 3000000 {
		return ""
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return ""
	}
	mime := ""
	if len(b) > 8 && string(b[:4]) == "\x89PNG" {
		mime = "image/png"
	} else if len(b) > 3 && b[0] == 0xff && b[1] == 0xd8 {
		mime = "image/jpeg"
	}
	if mime != "" {
		artData = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	return artData
}
func linuxRead(s string) (Media, time.Time) {
	if s == "" {
		return Media{Message: "Open Spotify or another MPRIS-compatible player."}, time.Now()
	}
	raw, e := prop(s, "Metadata")
	if e != nil {
		return Media{Message: "Waiting for media player…"}, time.Now()
	}
	m := metadata(raw)
	status, _ := prop(s, "PlaybackStatus")
	pos, _ := prop(s, "Position")
	sampledAt := time.Now()
	vol, e := prop(s, "Volume")
	d, _ := strconv.ParseFloat(m["mpris:length"], 64)
	name := strings.TrimPrefix(s, "org.mpris.MediaPlayer2.")
	r := Media{Title: m["xesam:title"], Artist: m["xesam:artist"], Album: m["xesam:album"], Player: name, Art: art(m["mpris:artUrl"]), Playing: strings.Contains(status, `"Playing"`), Position: number(pos) / 1e6, Duration: d / 1e6}
	if e == nil && strings.Contains(vol, "double") {
		v := number(vol)
		if v >= 0 && v <= 1 {
			r.Volume = &v
		}
	}
	return r, sampledAt
}
func linuxAction(s string, a Action) {
	if s == "" {
		return
	}
	prefix := "org.mpris.MediaPlayer2.Player."
	switch a.Cmd {
	case "toggle":
		bus(s, prefix+"PlayPause")
	case "previous":
		bus(s, prefix+"Previous")
	case "next":
		bus(s, prefix+"Next")
	case "volume":
		bus(s, "org.freedesktop.DBus.Properties.Set", "string:org.mpris.MediaPlayer2.Player", "string:Volume", fmt.Sprintf("variant:double:%f", a.Value))
	case "seek":
		b, _ := prop(s, "Position")
		delta := int64(a.Value*1e6 - number(b))
		bus(s, prefix+"Seek", fmt.Sprintf("int64:%d", delta))
	}
}
func mediaLoop() {
	t := time.NewTicker(1500 * time.Millisecond)
	defer t.Stop()
	s := player()
	updateAt(linuxRead(s))
	for {
		select {
		case a := <-calls:
			linuxAction(s, a)
		case <-t.C:
			s = player()
		}
		updateAt(linuxRead(s))
	}
}

// Separate volume worker prevents slow metadata requests from blocking a drag.
func volumeLoop() {
	for a := range volumeCalls {
		mu.RLock()
		name := state.Player
		mu.RUnlock()
		if name != "" {
			linuxAction("org.mpris.MediaPlayer2."+name, a)
		}
	}
}
