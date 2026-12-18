package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui.html windows.ps1 icon.ico
var assets embed.FS

type Media struct {
	Title    string   `json:"title"`
	Artist   string   `json:"artist"`
	Album    string   `json:"album"`
	Player   string   `json:"player"`
	Art      string   `json:"art"`
	Playing  bool     `json:"playing"`
	Position float64  `json:"position"`
	Duration float64  `json:"duration"`
	Volume   *float64 `json:"volume"`
	Peak     *float64 `json:"peak"`
	Message  string   `json:"message"`
}
type Action struct {
	Cmd   string  `json:"cmd"`
	Value float64 `json:"value"`
}
type Prefs struct {
	AutoHide            bool    `json:"autoHide"`
	AutoOpen            bool    `json:"autoOpen"`
	Topmost             bool    `json:"topmost"`
	Compact             bool    `json:"compact"`
	Opacity             float64 `json:"opacity"`
	Animation           bool    `json:"animation"`
	OnlineCover         bool    `json:"onlineCover"`
	CoverDefaultVersion int     `json:"coverDefaultVersion"`
	HasPosition         bool    `json:"hasPosition"`
	WindowX             int32   `json:"windowX"`
	WindowY             int32   `json:"windowY"`
}

var mu sync.RWMutex
var state = Media{Message: "Waiting for a media player…"}
var prefs = Prefs{Topmost: true, Compact: true, Opacity: 1, Animation: true, OnlineCover: true, CoverDefaultVersion: 1}
var demo bool
var settingsPath string
var calls = make(chan Action, 32)
var volumeCalls = make(chan Action, 1)
var pendingVolumeUntil time.Time
var pendingVolume float64
var pendingVolumePlayer string
var winCalls = make(chan string, 8)
var profile string
var quit = make(chan struct{}, 1)
var mediaQuiet atomic.Bool
var mediaWake = make(chan struct{}, 1)
var volumeWake = make(chan struct{}, 1)

func setMediaQuiet(quiet bool) {
	if mediaQuiet.Swap(quiet) != quiet {
		select {
		case mediaWake <- struct{}{}:
		default:
		}
		select {
		case volumeWake <- struct{}{}:
		default:
		}
	}
}
func mediaReadInterval(quiet bool) time.Duration {
	if quiet {
		return 2 * time.Second
	}
	return 450 * time.Millisecond
}

type mediaPacket struct {
	Media
	ArtUnchanged bool  `json:"artUnchanged"`
	SampledAtMS  int64 `json:"sampledAtMs"`
}

func unpackMedia(p mediaPacket, previous Media) Media {
	m := p.Media
	if p.ArtUnchanged && coverMediaKey(m) == coverMediaKey(previous) {
		m.Art = previous.Art
	}
	return m
}

// Always-on-top is the v0.6 display policy, including migrated preferences.
func displayPolicy(p Prefs) Prefs {
	p.Topmost = true
	p.AutoHide = false
	p.AutoOpen = false
	return p
}
func savePrefs() {
	b, _ := json.MarshalIndent(prefs, "", "  ")
	_ = os.WriteFile(settingsPath, b, 0600)
}
func currentPrefs() Prefs { mu.RLock(); defer mu.RUnlock(); return prefs }

var stateAt = time.Now()
var pendingToggleUntil time.Time
var pendingPlaying bool
var pendingKey string
var pendingSeekUntil time.Time
var pendingSeekKey string

func mediaKey(m Media) string { return m.Player + "\x00" + m.Title + "\x00" + m.Artist }

// Sample time excludes the time spent fetching artwork and audio levels.
func mediaAt(m Media, at, now time.Time) Media {
	if m.Playing && !demo && m.Duration > 0 {
		m.Position = math.Min(m.Duration, m.Position+math.Max(0, now.Sub(at).Seconds()))
	}
	return m
}
func packetTime(ms int64, now time.Time) time.Time {
	if ms > 0 {
		t := time.UnixMilli(ms)
		if !t.After(now) && now.Sub(t) <= 15*time.Second {
			return t
		}
	}
	return now
}
func update(m Media) { updateAt(m, time.Now()) }
func updateAt(m Media, sampledAt time.Time) {
	mu.Lock()
	defer mu.Unlock()
	now := time.Now()
	m = mediaAt(m, sampledAt, now)
	if now.Before(pendingToggleUntil) && mediaKey(m) == pendingKey {
		if m.Playing == pendingPlaying {
			pendingToggleUntil = time.Time{}
		} else {
			m.Playing = pendingPlaying
			m.Position = mediaAt(state, stateAt, now).Position
		}
	} else {
		pendingToggleUntil = time.Time{}
	}
	// A poll already in flight can arrive after an optimistic seek. Keep the
	// requested position briefly until the player confirms it, then accept
	// authoritative state if the player did not support the seek.
	if now.Before(pendingSeekUntil) && lyricKey(m) == pendingSeekKey {
		expected := mediaAt(state, stateAt, now).Position
		if abs(m.Position-expected) <= .8 {
			pendingSeekUntil = time.Time{}
		} else {
			m.Position = expected
		}
	} else {
		pendingSeekUntil = time.Time{}
	}
	if time.Now().Before(pendingVolumeUntil) && m.Player == pendingVolumePlayer && m.Volume != nil {
		if abs(*m.Volume-pendingVolume) < .005 {
			pendingVolumeUntil = time.Time{}
		} else {
			v := pendingVolume
			m.Volume = &v
		}
	} else {
		pendingVolumeUntil = time.Time{}
	}
	state = m
	stateAt = now
}
func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
func enqueueAction(a Action) bool {
	mu.Lock()
	defer mu.Unlock()
	if a.Cmd == "volume" {
		if state.Volume == nil || state.Player == "" {
			return false
		}
		// Latest value wins: never queue a backlog of obsolete slider positions.
		select {
		case <-volumeCalls:
		default:
		}
		volumeCalls <- a
		optimisticLocked(a)
		return true
	}
	select {
	case calls <- a:
		optimisticLocked(a)
		return true
	default:
		return false
	}
}
func optimisticLocked(a Action) {
	if a.Cmd == "toggle" && state.Title != "" {
		if state.Playing {
			state.Position += time.Since(stateAt).Seconds()
		}
		state.Playing = !state.Playing
		pendingPlaying = state.Playing
		pendingKey = mediaKey(state)
		pendingToggleUntil = time.Now().Add(1500 * time.Millisecond)
		stateAt = time.Now()
	} else if a.Cmd == "seek" {
		state.Position = math.Max(0, math.Min(state.Duration, a.Value))
		stateAt = time.Now()
		pendingSeekUntil = stateAt.Add(1500 * time.Millisecond)
		pendingSeekKey = lyricKey(state)
	} else if a.Cmd == "volume" {
		v := a.Value
		state.Volume = &v
		pendingVolume = v
		pendingVolumePlayer = state.Player
		pendingVolumeUntil = time.Now().Add(2 * time.Second)
	}
}

func demoAction(a Action) {
	mu.Lock()
	defer mu.Unlock()
	switch a.Cmd {
	case "toggle":
		state.Playing = !state.Playing
	case "next", "previous":
		if state.Title == "Midnight Drive" {
			state.Title = "Blue Horizon"
			state.Artist = "MusicBar Demo"
		} else {
			state.Title = "Midnight Drive"
			state.Artist = "MusicBar Demo"
		}
		state.Position = 0
	case "seek":
		state.Position = a.Value
	case "volume":
		v := a.Value
		state.Volume = &v
	}
}
func main() {
	for _, a := range os.Args[1:] {
		if a == "--demo" {
			demo = true
		}
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		cfg = os.TempDir()
	}
	dir := filepath.Join(cfg, "MusicBar")
	_ = os.MkdirAll(dir, 0700)
	settingsPath = filepath.Join(dir, "settings.json")
	if b, e := os.ReadFile(settingsPath); e == nil {
		// A missing marker identifies settings from v0.6 or earlier.
		prefs.CoverDefaultVersion = 0
		_ = json.Unmarshal(b, &prefs)
		prefs = migrateCoverPrefs(prefs)
	}
	prefs = displayPolicy(prefs)
	savePrefs()
	profile, err = os.MkdirTemp("", "musicbar-browser-")
	if err != nil {
		fatal(err)
		return
	}
	defer os.RemoveAll(profile)
	if demo {
		v := 0.68
		p := 0.35
		update(Media{Title: "Midnight Drive", Artist: "MusicBar Demo", Player: "Demo player", Playing: true, Position: 84, Duration: 213, Volume: &v, Peak: &p, Message: "Demo mode — no real audio"})
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for range t.C {
				mu.Lock()
				if state.Playing {
					state.Position++
					if state.Position >= state.Duration {
						state.Position = 0
					}
				}
				mu.Unlock()
			}
		}()
	} else {
		// Native Windows starts in the tray. Avoid starting the audio writer
		// before Spotify (or the user) actually opens the widget.
		if runtime.GOOS == "windows" && os.Getenv("MUSICBAR_HEADLESS") != "1" {
			mediaQuiet.Store(true)
		}
		go mediaLoop()
		go volumeLoop()
	}
	if runtime.GOOS == "windows" && os.Getenv("MUSICBAR_HEADLESS") != "1" {
		nativeDesktop()
		return
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		fatal(e)
		return
	}
	defer ln.Close()
	token := make([]byte, 24)
	if _, e = rand.Read(token); e != nil {
		fatal(e)
		return
	}
	base := "/" + hex.EncodeToString(token)
	origin := "http://" + ln.Addr().String()
	url := origin + base + "/"
	mux := http.NewServeMux()
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: https:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != ln.Addr().String() {
			http.Error(w, "invalid host", 403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, base+"/")
		if r.Method == "POST" && r.Header.Get("Origin") != origin {
			http.Error(w, "invalid origin", 403)
			return
		}
		switch path {
		case "":
			if r.Method != "GET" {
				http.Error(w, "method", 405)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			b, _ := assets.ReadFile("ui.html")
			w.Write(b)
		case "state":
			if r.Method != "GET" {
				http.Error(w, "method", 405)
				return
			}
			mu.RLock()
			m, p := mediaAt(state, stateAt, time.Now()), prefs
			mu.RUnlock()
			if m.Art == "" {
				requestCover(m, p)
				m.Art = getCover(m, p)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(struct {
				Media     Media  `json:"media"`
				Prefs     Prefs  `json:"prefs"`
				Platform  string `json:"platform"`
				LyricsKey string `json:"lyricsKey"`
			}{m, p, runtime.GOOS, lyricKey(m)})
		case "lyrics":
			if r.Method != "GET" {
				http.Error(w, "method", 405)
				return
			}
			mu.RLock()
			m := state
			mu.RUnlock()
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(struct {
				Key string `json:"key"`
				Lyrics
			}{lyricKey(m), getLyrics(m)})
		case "action":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			var a Action
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&a) != nil {
				http.Error(w, "invalid", 400)
				return
			}
			switch a.Cmd {
			case "toggle", "next", "previous", "seek", "volume":
				if a.Value < 0 || a.Value > 86400 || (a.Cmd == "volume" && a.Value > 1) {
					http.Error(w, "range", 400)
					return
				}
				if demo {
					demoAction(a)
				} else {
					if !enqueueAction(a) {
						http.Error(w, "busy", 503)
						return
					}
				}
			case "lyrics-open", "lyrics-close":
				if a.Cmd == "lyrics-close" {
					stopLyrics()
				}
				select {
				case winCalls <- a.Cmd:
				default:
				}
			case "minimize":
				select {
				case winCalls <- "minimize":
				default:
				}
			case "quit":
				select {
				case quit <- struct{}{}:
				default:
				}
			default:
				http.Error(w, "unknown", 400)
				return
			}
			w.WriteHeader(204)
		case "prefs":
			if r.Method != "POST" {
				http.Error(w, "method", 405)
				return
			}
			var p Prefs
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.Opacity < 0.6 || p.Opacity > 1 {
				http.Error(w, "invalid", 400)
				return
			}
			mu.Lock()
			p.CoverDefaultVersion = 1
			prefs = displayPolicy(p)
			savePrefs()
			mu.Unlock()
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	go srv.Serve(ln)
	if os.Getenv("MUSICBAR_HEADLESS") == "1" {
		fmt.Println(url)
		<-quit
		return
	}
	cmd, e := launchBrowser(url)
	if e != nil {
		fatal(e)
		return
	}
	go desktopLoop()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-quit:
		time.Sleep(200 * time.Millisecond)
		_ = cmd.Process.Kill()
		<-done
	}
}
func launchBrowser(url string) (*exec.Cmd, error) {
	var candidates []string
	if runtime.GOOS == "windows" {
		for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if root != "" {
				for _, tail := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `Chromium\Application\chrome.exe`} {
					candidates = append(candidates, filepath.Join(root, tail))
				}
			}
		}
		candidates = append(candidates, "msedge.exe", "chrome.exe")
	} else {
		candidates = []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge", "brave-browser"}
	}
	for _, name := range candidates {
		path, e := exec.LookPath(name)
		if e != nil {
			continue
		}
		args := []string{"--app=" + url, "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--disable-extensions", "--window-size=430,200"}
		cmd := exec.Command(path, args...)
		if e = cmd.Start(); e == nil {
			return cmd, nil
		}
	}
	return nil, fmt.Errorf("MusicBar needs an installed Chromium-based browser (Edge, Chrome or Chromium).")
}
