package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var gdi = syscall.NewLazyDLL("gdi32.dll")
var k32 = syscall.NewLazyDLL("kernel32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var wH uintptr
var scale = 1.0
var renderScale = 1.0
var pressAt, shownAt time.Time
var pressControl string
var hoverX, hoverY int32 = -1, -1
var lastPaint time.Time
var lastPaintedMedia Media
var lastPaintedPrefs Prefs
var lastPaintedCover string
var lastPaintedLyrics Lyrics
var nativeTimerInterval uintptr

func nativeTimer(ms uintptr) {
	if nativeTimerInterval != ms && wH != 0 {
		if up("SetTimer", wH, 1, ms, 0) != 0 {
			nativeTimerInterval = ms
		}
	}
}
func sameLevel(a, b *float64) bool { return a == b || (a != nil && b != nil && *a == *b) }
func sameVisualMedia(a, b Media) bool {
	return a.Title == b.Title && a.Artist == b.Artist && a.Album == b.Album && a.Player == b.Player && a.Art == b.Art && a.Playing == b.Playing && a.Position == b.Position && a.Duration == b.Duration && sameLevel(a.Volume, b.Volume) && sameLevel(a.Peak, b.Peak) && a.Message == b.Message
}

var smoothPeak float64
var windowW, windowHeight int32 = 420, 134
var lyricsOpen bool

const lyricsWidth int32 = 322
const lyricsGap int32 = 8

var lyricsOnLeft bool
var lyricLineChanged time.Time
var paintedLyricKey string
var nativeLyricCursor lyricCursor

func totalWidth() int32 {
	if lyricsOpen {
		return windowW + lyricsGap + lyricsWidth
	}
	return windowW
}
func panelX() int32 {
	if lyricsOnLeft {
		return 0
	}
	return windowW + lyricsGap
}
func playerX() int32 {
	if lyricsOpen && lyricsOnLeft {
		return lyricsWidth + lyricsGap
	}
	return 0
}
func toggleNativeLyrics() {
	var rr rect
	getrect.Call(wH, uintptr(unsafe.Pointer(&rr)))
	x := rr.L + dp(playerX())
	lyricsOpen = !lyricsOpen
	lyricsOnLeft = false
	if lyricsOpen {
		if v, ok := bounds(wH); ok && x+dp(totalWidth()) > v.Work.R && x-dp(lyricsWidth+lyricsGap) >= v.Work.L {
			lyricsOnLeft = true
		}
	}
	if !lyricsOpen {
		stopLyrics()
	}
	x -= dp(playerX())
	if v, ok := bounds(wH); ok {
		if x+dp(totalWidth()) > v.Work.R {
			x = v.Work.R - dp(totalWidth())
		}
		if x < v.Work.L {
			x = v.Work.L
		}
	}
	pos.Call(wH, ^uintptr(0), uintptr(x), uintptr(rr.T), uintptr(dp(totalWidth())), uintptr(dp(windowHeight)), 0x10)
	lyricLineChanged = time.Now()
	paintedLyricKey = ""
	nativeLyricCursor = lyricCursor{}
	repaint()
}

// The same three fixed slots are used at every lyric transition.
func paintLyrics(dc uintptr, m Media, p Prefs, now time.Time) {
	x := panelX()
	black := color(0, 0, 0)
	box(dc, x, 0, lyricsWidth, windowHeight, black)
	l := getLyrics(m)
	lastPaintedLyrics = l
	if len(l.Lines) == 0 {
		nativeLyricCursor = lyricCursor{}
		paintedLyricKey = ""
		label(dc, l.Status, x+14, 45, lyricsWidth-28, 44, fontNormal, dim, true)
		return
	}
	i := nativeLyricCursor.index(lyricKey(m), l.Lines, m.Position, m.Playing)
	k := fmt.Sprintf("%s:%d", lyricKey(m), i)
	if k != paintedLyricKey {
		paintedLyricKey = k
		lyricLineChanged = now
	}
	t := 1.0
	if p.Animation {
		t = easeOut(now.Sub(lyricLineChanged).Seconds() / .24)
	}
	prev, active, next := lyricTexts(l.Lines, i)
	label(dc, prev, x+14, 12, lyricsWidth-28, 24, fontNormal, color(100, 100, 105), true)
	label(dc, next, x+14, 98, lyricsWidth-28, 24, fontNormal, color(137, 137, 142), true)
	if active == "" {
		return
	}
	// Measure and vertically center wrapped text in a fixed, clipped region.
	old := gp("SelectObject", dc, fontTitle)
	gp("SetBkMode", dc, 1)
	gp("SetTextColor", dc, mix(color(145, 145, 150), color(255, 255, 255), .60+.40*t))
	r := rect{dp(x + 14), dp(39), dp(x + lyricsWidth - 14), dp(95)}
	measure := r
	const flags = 0x10 | 1 | 0x800 // word-wrap, center, literal ampersands
	up("DrawTextW", dc, ptr(wide(active)), ^uintptr(0), uintptr(unsafe.Pointer(&measure)), flags|0x400)
	height := measure.B - measure.T
	available := r.B - r.T
	if height < available {
		r.T += (available - height) / 2
	}
	r.T += dp(int32(3 * (1 - t)))
	saved := gp("SaveDC", dc)
	gp("IntersectClipRect", dc, uintptr(dp(x+14)), uintptr(dp(39)), uintptr(dp(x+lyricsWidth-14)), uintptr(dp(95)))
	up("DrawTextW", dc, ptr(wide(active)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x8000)
	gp("RestoreDC", dc, saved)
	gp("SelectObject", dc, old)
}

var lastForeground uintptr
var lastRaise time.Time
var popupOpen bool
var closingAt time.Time
var wasMinimized bool
var hoverAmount = map[string]float64{}
var paintedTrack string
var trackChangedAt time.Time
var paintedPosition, paintedVolume float64
var sliderTrack string
var lastFrameAt time.Time
var nativeArtKey string
var rejectedArt string
var nativePixels []byte
var artFadePixels []byte
var artChangedAt time.Time
var artW, artH int32
var dragMode string
var dragValue float64
var lastDragVolume float64 = -1
var lastDragSent time.Time
var fontNormal, fontTitle, fontSmall uintptr
var iconHandle uintptr

type point struct{ X, Y int32 }
type winMessage struct {
	H       uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	SmallIcon                          uintptr
}
type paintStruct struct {
	DC              uintptr
	Erase           int32
	Paint           rect
	Restore, Update int32
	Reserved        [32]byte
}
type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	ClrUsed, ClrImportant  uint32
}

func wide(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}
func ptr(p *uint16) uintptr { return uintptr(unsafe.Pointer(p)) }

var userProcs = map[string]*syscall.LazyProc{}
var gdiProcs = map[string]*syscall.LazyProc{}

func cached(dll *syscall.LazyDLL, cache map[string]*syscall.LazyProc, name string, a ...uintptr) uintptr {
	p := cache[name]
	if p == nil {
		p = dll.NewProc(name)
		cache[name] = p
	}
	r, _, _ := p.Call(a...)
	return r
}
func up(name string, a ...uintptr) uintptr { return cached(u, userProcs, name, a...) }
func gp(name string, a ...uintptr) uintptr { return cached(gdi, gdiProcs, name, a...) }
func dp(n int32) int32                     { return int32(float64(n)*renderScale + .5) }
func color(r, g, b uint32) uintptr         { return uintptr(r | g<<8 | b<<16) }

var ink = color(245, 246, 255)
var dim = color(169, 178, 205)
var violet = color(166, 139, 250)
var bg = color(20, 25, 43)
var rail = color(55, 61, 84)

func box(dc uintptr, x, y, w, h int32, c uintptr) {
	r := rect{dp(x), dp(y), dp(x + w), dp(y + h)}
	b := gp("CreateSolidBrush", c)
	up("FillRect", dc, uintptr(unsafe.Pointer(&r)), b)
	gp("DeleteObject", b)
}
func rounded(dc uintptr, x, y, w, h, r int32, c uintptr) {
	b := gp("CreateSolidBrush", c)
	old := gp("SelectObject", dc, b)
	pen := gp("SelectObject", dc, gp("GetStockObject", 8))
	gp("RoundRect", dc, uintptr(dp(x)), uintptr(dp(y)), uintptr(dp(x+w)), uintptr(dp(y+h)), uintptr(dp(r)), uintptr(dp(r)))
	gp("SelectObject", dc, pen)
	gp("SelectObject", dc, old)
	gp("DeleteObject", b)
}
func line(dc uintptr, x, y, x2, y2 int32, c uintptr, width int32) {
	p := gp("CreatePen", 0, uintptr(dp(width)), c)
	old := gp("SelectObject", dc, p)
	gp("MoveToEx", dc, uintptr(dp(x)), uintptr(dp(y)), 0)
	gp("LineTo", dc, uintptr(dp(x2)), uintptr(dp(y2)))
	gp("SelectObject", dc, old)
	gp("DeleteObject", p)
}
func label(dc uintptr, s string, x, y, w, h int32, f, c uintptr, center bool) {
	old := gp("SelectObject", dc, f)
	gp("SetBkMode", dc, 1)
	gp("SetTextColor", dc, c)
	r := rect{dp(x), dp(y), dp(x + w), dp(y + h)}
	flags := uintptr(0x20 | 0x4 | 0x8000 | 0x800)
	if center {
		flags |= 1
	}
	up("DrawTextW", dc, ptr(wide(s)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	gp("SelectObject", dc, old)
}
func font(size, weight int32) uintptr {
	return gp("CreateFontW", uintptr(-dp(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, ptr(wide("Segoe UI")))
}
func ts(v float64) string {
	if v < 0 {
		v = 0
	}
	return fmt.Sprintf("%d:%02d", int(v)/60, int(v)%60)
}
func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
func slider(dc uintptr, x, y, w int32, v float64, enabled bool) {
	rounded(dc, x, y+5, w, 4, 4, rail)
	if !enabled {
		return
	}
	n := int32(float64(w) * clamp(v))
	if n > 0 {
		rounded(dc, x, y+5, n, 4, 4, violet)
	}
	rounded(dc, x+n-4, y+2, 8, 10, 8, violet)
}
func refreshArt(s string) {
	if s == nativeArtKey {
		return
	}
	nativeArtKey = s
	nativePixels = nil
	if !strings.HasPrefix(s, "data:") {
		return
	}
	i := strings.Index(s, ",")
	if i < 0 {
		return
	}
	b, e := base64.StdEncoding.DecodeString(s[i+1:])
	if e != nil {
		return
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return
	}
	im, _, e := image.Decode(bytes.NewReader(b))
	if e != nil {
		return
	}
	bounds := im.Bounds()
	artW, artH = 256, 256
	nativePixels = make([]byte, 256*256*4)
	artChangedAt = time.Now()
	side := bounds.Dx()
	if bounds.Dy() < side {
		side = bounds.Dy()
	}
	ox := bounds.Min.X + (bounds.Dx()-side)/2
	oy := bounds.Min.Y + (bounds.Dy()-side)/2
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			r, g, b, _ := im.At(ox+x*side/256, oy+y*side/256).RGBA()
			i := (y*256 + x) * 4
			nativePixels[i] = byte(b >> 8)
			nativePixels[i+1] = byte(g >> 8)
			nativePixels[i+2] = byte(r >> 8)
		}
	}
}
func artPaint(dc uintptr, animation bool) {
	rounded(dc, 12, 33, 57, 57, 13, color(52, 48, 99))
	if len(nativePixels) == 0 {
		label(dc, "♫", 12, 33, 57, 57, fontTitle, violet, true)
		return
	}
	r := gp("CreateRoundRectRgn", uintptr(dp(12+playerX())), uintptr(dp(33)), uintptr(dp(69+playerX())), uintptr(dp(90)), uintptr(dp(13)), uintptr(dp(13)))
	saved := gp("SaveDC", dc)
	gp("SelectClipRgn", dc, r)
	bi := bitmapHeader{Size: 40, Width: artW, Height: -artH, Planes: 1, BitCount: 32}
	gp("SetStretchBltMode", dc, 4)
	gp("SetBrushOrgEx", dc, 0, 0, 0)
	pixels := nativePixels
	if animation && time.Since(artChangedAt) < 280*time.Millisecond {
		a := easeOut(time.Since(artChangedAt).Seconds() / .28)
		if len(artFadePixels) != len(nativePixels) {
			artFadePixels = make([]byte, len(nativePixels))
		}
		for i := 0; i < len(nativePixels); i += 4 {
			artFadePixels[i] = byte(float64(nativePixels[i])*a + 99*(1-a))
			artFadePixels[i+1] = byte(float64(nativePixels[i+1])*a + 48*(1-a))
			artFadePixels[i+2] = byte(float64(nativePixels[i+2])*a + 52*(1-a))
		}
		pixels = artFadePixels
	}
	gp("StretchDIBits", dc, uintptr(dp(12)), uintptr(dp(33)), uintptr(dp(57)), uintptr(dp(57)), 0, 0, uintptr(artW), uintptr(artH), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&bi)), 0, 0x00cc0020)
	gp("RestoreDC", dc, saved)
	gp("DeleteObject", r)
}
func snapshot() (Media, Prefs) {
	mu.RLock()
	defer mu.RUnlock()
	m := mediaAt(state, stateAt, time.Now())
	return m, prefs
}

// Paint at 2x physical resolution, then downsample with a premultiplied alpha edge.
func dib(dc uintptr, w, h int32) (uintptr, uintptr, []byte, func()) {
	mem := gp("CreateCompatibleDC", dc)
	if mem == 0 {
		return 0, 0, nil, func() {}
	}
	bi := bitmapHeader{Size: 40, Width: w, Height: -h, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bm := gp("CreateDIBSection", mem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bm == 0 || bits == nil {
		gp("DeleteDC", mem)
		return 0, 0, nil, func() {}
	}
	old := gp("SelectObject", mem, bm)
	return mem, bm, unsafe.Slice((*byte)(bits), int(w*h*4)), func() { gp("SelectObject", mem, old); gp("DeleteObject", bm); gp("DeleteDC", mem) }
}

// Surfaces are owned by the UI thread and reused until the physical size changes.
var frameSurfaces struct {
	w, h                              int32
	hiDC, loDC                        uintptr
	hi, lo                            []byte
	releaseHi, releaseLo              func()
	mask                              []byte
	maskPlayer, maskPanel, maskRadius int32
}

func releaseFrameSurfaces() {
	if frameSurfaces.releaseHi != nil {
		frameSurfaces.releaseHi()
	}
	if frameSurfaces.releaseLo != nil {
		frameSurfaces.releaseLo()
	}
	frameSurfaces.hiDC, frameSurfaces.loDC = 0, 0
	frameSurfaces.hi, frameSurfaces.lo, frameSurfaces.mask = nil, nil, nil
	frameSurfaces.releaseHi, frameSurfaces.releaseLo = nil, nil
}
func frameBuffers(dc uintptr, w, h int32) bool {
	if frameSurfaces.hiDC != 0 && frameSurfaces.loDC != 0 && frameSurfaces.w == w && frameSurfaces.h == h {
		return true
	}
	releaseFrameSurfaces()
	frameSurfaces.w, frameSurfaces.h = w, h
	frameSurfaces.hiDC, _, frameSurfaces.hi, frameSurfaces.releaseHi = dib(dc, w*2, h*2)
	frameSurfaces.loDC, _, frameSurfaces.lo, frameSurfaces.releaseLo = dib(dc, w, h)
	if frameSurfaces.hiDC == 0 || frameSurfaces.loDC == 0 {
		releaseFrameSurfaces()
		return false
	}
	return true
}
func polygon(dc uintptr, pts []point, c uintptr) {
	for i := range pts {
		pts[i].X = dp(pts[i].X)
		pts[i].Y = dp(pts[i].Y)
	}
	b := gp("CreateSolidBrush", c)
	ob := gp("SelectObject", dc, b)
	op := gp("SelectObject", dc, gp("GetStockObject", 8))
	gp("Polygon", dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	gp("SelectObject", dc, op)
	gp("SelectObject", dc, ob)
	gp("DeleteObject", b)
}
func playbackIcon(dc uintptr, x, y int32, kind string, c uintptr) {
	switch kind {
	case "pause":
		rounded(dc, x-5, y-6, 4, 12, 2, c)
		rounded(dc, x+2, y-6, 4, 12, 2, c)
	case "play":
		polygon(dc, []point{{x - 4, y - 7}, {x + 7, y}, {x - 4, y + 7}}, c)
	case "previous":
		rounded(dc, x-7, y-6, 3, 12, 2, c)
		polygon(dc, []point{{x + 6, y - 7}, {x - 3, y}, {x + 6, y + 7}}, c)
	case "next":
		rounded(dc, x+5, y-6, 3, 12, 2, c)
		polygon(dc, []point{{x - 5, y - 7}, {x + 4, y}, {x - 5, y + 7}}, c)
	}
}
func mix(a, b uintptr, t float64) uintptr {
	var c uintptr
	for i := uint(0); i < 24; i += 8 {
		c |= uintptr(float64((a>>i)&255)*(1-t)+float64((b>>i)&255)*t+.5) << i
	}
	return c
}
func paintNative(h uintptr) {
	var ps paintStruct
	dc := up("BeginPaint", h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	defer up("EndPaint", h, uintptr(unsafe.Pointer(&ps)))
	if hiddenToTray || up("IsIconic", h) != 0 {
		return
	}
	w, hh := dp(totalWidth()), dp(windowHeight)
	if w < 1 || hh < 1 {
		return
	}
	if !frameBuffers(dc, w, hh) {
		return
	}
	mem, hi, out, lo := frameSurfaces.hiDC, frameSurfaces.hi, frameSurfaces.loDC, frameSurfaces.lo
	// Reset the source, including the gap between independent cards.
	clear(hi)
	renderScale = scale * 2
	defer func() { renderScale = scale }()

	m, p := snapshot()
	now := time.Now()
	dt := math.Min(.15, now.Sub(lastFrameAt).Seconds())
	lastFrameAt = now
	key := mediaKey(m)
	if key != paintedTrack {
		if paintedTrack != "" {
			trackChangedAt = now
		}
		paintedTrack = key
	}
	trackT := 1.0
	if p.Animation && !trackChangedAt.IsZero() {
		trackT = easeOut(now.Sub(trackChangedAt).Seconds() / .30)
	}
	if m.Art != "" && m.Art != rejectedArt {
		refreshArt(m.Art)
		if len(nativePixels) == 0 {
			rejectedArt = m.Art
			_ = os.WriteFile(filepath.Join(filepath.Dir(settingsPath), "artwork-status.txt"), []byte("Thumbnail received, but could not decode image."), 0600)
		}
	}
	lastPaintedCover = ""
	if m.Art == "" || m.Art == rejectedArt {
		requestCover(m, p)
		lastPaintedCover = getCover(m, p)
		refreshArt(lastPaintedCover)
	}
	lastPaintedMedia, lastPaintedPrefs = m, p

	// Offset the player drawing when lyrics have to open to the left.
	gp("SetViewportOrgEx", mem, uintptr(dp(playerX())), 0, 0)
	box(mem, 0, 0, windowW, windowHeight, bg)
	rounded(mem, 0, 0, windowW, windowHeight, 26, color(76, 78, 113))
	rounded(mem, 1, 1, windowW-2, windowHeight-2, 25, bg)
	label(mem, "♫  MUSICBAR", 13, 6, 160, 20, fontSmall, violet, false)
	label(mem, "Lyrics", windowW-145, 5, 58, 22, fontSmall, mix(dim, violet, map[bool]float64{true: 1, false: 0}[lyricsOpen]), true)
	label(mem, "⚙", windowW-83, 5, 25, 22, fontNormal, dim, true)
	label(mem, "−", windowW-55, 5, 25, 22, fontNormal, dim, true)
	label(mem, "×", windowW-29, 5, 24, 22, fontNormal, dim, true)
	artPaint(mem, p.Animation)
	title := m.Title
	artist := m.Artist
	if title == "" {
		title = "No music playing"
		artist = "Open Spotify or another player"
	}
	// New track slides into place; fade through the card color.
	shift := int32(math.Round(5 * (1 - trackT)))
	label(mem, title, 80+shift, 32, windowW-200-shift, 22, fontTitle, mix(bg, ink, .35+.65*trackT), false)
	label(mem, artist, 80+shift, 55, windowW-200-shift, 17, fontNormal, mix(bg, dim, .35+.65*trackT), false)
	v := 0.0
	if m.Duration > 0 {
		v = m.Position / m.Duration
	}
	if dragMode == "seek" {
		v = dragValue
	}
	if sliderTrack != key || !p.Animation || dragMode == "seek" {
		paintedPosition = v
	} else {
		paintedPosition += (v - paintedPosition) * (1 - math.Exp(-dt*22))
	}
	sliderTrack = key
	label(mem, ts(v*m.Duration), 80, 74, 28, 17, fontSmall, dim, false)
	slider(mem, 112, 75, windowW-260, paintedPosition, m.Duration > 0)
	label(mem, ts(m.Duration), windowW-143, 74, 34, 17, fontSmall, dim, false)
	x := windowW - 99
	for _, item := range []struct {
		x    int32
		name string
	}{{x + 6, "previous"}, {x + 41, "toggle"}, {x + 76, "next"}} {
		hovered := hoverX >= item.x-17 && hoverX <= item.x+17 && hoverY >= 34 && hoverY <= 73
		target := 0.0
		if hovered {
			target = 1
		}
		if p.Animation {
			hoverAmount[item.name] += (target - hoverAmount[item.name]) * (1 - math.Exp(-dt*18))
		} else {
			hoverAmount[item.name] = target
		}
		amt := hoverAmount[item.name]
		rad := 28.0
		c := mix(bg, color(44, 48, 74), amt)
		if item.name == "toggle" {
			rad = 36 + 2*amt
			c = mix(color(91, 74, 153), violet, .15*amt)
		}
		if p.Animation && pressControl == item.name {
			t := clamp(now.Sub(pressAt).Seconds() / .30)
			// Compression followed by a small spring overshoot.
			rad *= 1 - .15*math.Sin(t*math.Pi*2)*math.Exp(-2*t)
			c = mix(c, violet, .22*(1-t))
		}
		r := int32(math.Round(rad))
		if item.name == "toggle" || amt > .01 {
			rounded(mem, item.x-r/2, 54-r/2, r, r, r, c)
		}
		kind := item.name
		if kind == "toggle" {
			kind = "play"
			if m.Playing {
				kind = "pause"
			}
		}
		playbackIcon(mem, item.x, 54, kind, ink)
	}
	line(mem, 13, 97, windowW-13, 97, rail, 1)
	label(mem, "◖))", 13, 103, 26, 20, fontSmall, dim, true)
	vol := 0.0
	if m.Volume != nil {
		vol = *m.Volume
	}
	if dragMode == "volume" {
		vol = dragValue
	}
	if !p.Animation || dragMode == "volume" {
		paintedVolume = vol
	} else {
		paintedVolume += (vol - paintedVolume) * (1 - math.Exp(-dt*22))
	}
	slider(mem, 44, 106, 83, paintedVolume, m.Volume != nil)
	vs := "—"
	if m.Volume != nil {
		vs = fmt.Sprintf("%d%%", int(vol*100+.5))
	}
	label(mem, vs, 132, 103, 42, 20, fontSmall, dim, false)
	targetPeak := 0.0
	if m.Peak != nil && m.Playing {
		targetPeak = clamp(*m.Peak)
	}
	smoothPeak += (targetPeak - smoothPeak) * .24
	for i := int32(0); i < 7; i++ {
		pk := 0.0
		if m.Peak != nil && m.Playing {
			pk = smoothPeak
			if p.Animation {
				pk *= .75 + .25*math.Sin(float64(i)*1.7+float64(time.Now().UnixMilli()%100000)/105)
			}
		}
		ht := int32(3 + pk*float64(9+(i*7)%10))
		rounded(mem, 184+i*5, 114-ht/2, 3, ht, 3, violet)
	}
	player := m.Player
	if player == "" {
		player = m.Message
	}
	label(mem, player, 230, 103, windowW-244, 20, fontSmall, dim, false)
	gp("SetViewportOrgEx", mem, 0, 0, 0)
	if lyricsOpen {
		paintLyrics(mem, m, p, now)
	}
	gp("GdiFlush")
	renderScale = scale
	// Animate within the original layered window: no desktop reflow, no focus stealing.
	elapsed := now.Sub(shownAt).Seconds()
	openness := 1.0
	if p.Animation && elapsed < .32 {
		openness = easeOut(elapsed / .32)
	}
	if !closingAt.IsZero() {
		openness = 1 - easeInOut(now.Sub(closingAt).Seconds()/.23)
	}
	zoom := .80 + .20*openness
	lift := 15 * (1 - openness) * scale
	// Premultiplied alpha with subpixel coverage, supersampled interior.
	radius := float64(dp(13))
	left := (float64(w) - float64(w)*zoom) / 2
	top := (float64(hh)-float64(hh)*zoom)/2 + lift
	if openness == 1 {
		px, panel, rad := dp(playerX()), int32(-1), dp(13)
		if lyricsOpen {
			panel = dp(panelX())
		}
		if frameSurfaces.mask == nil || frameSurfaces.maskPlayer != px || frameSurfaces.maskPanel != panel || frameSurfaces.maskRadius != rad {
			frameSurfaces.mask = roundedFrameMask(int(w), int(hh), int(px), int(dp(windowW)), int(panel), int(dp(lyricsWidth)), float64(rad))
			frameSurfaces.maskPlayer, frameSurfaces.maskPanel, frameSurfaces.maskRadius = px, panel, rad
		}
		compositeSettled(lo, hi, frameSurfaces.mask, int(w), int(hh))
	} else {
		clear(lo)
		stride := int(w * 2 * 4)
		for y := int32(0); y < hh; y++ {
			for x := int32(0); x < w; x++ {
				i := int((y*w + x) * 4)
				sx := (float64(x)+.5-left)/zoom - .5
				sy := (float64(y)+.5-top)/zoom - .5
				if sx < -.5 || sy < -.5 || sx >= float64(w)-.5 || sy >= float64(hh)-.5 {
					continue
				}
				xx, yy := int32(sx+.5), int32(sy+.5)
				j := int((yy*2*w*2 + xx*2) * 4)
				// Independent rounded alpha masks preserve a transparent gap.
				localX := sx - float64(dp(playerX()))
				cardW := float64(dp(windowW))
				if localX < -.5 || localX >= cardW-.5 {
					if !lyricsOpen {
						continue
					}
					localX = sx - float64(dp(panelX()))
					cardW = float64(dp(lyricsWidth))
					if localX < -.5 || localX >= cardW-.5 {
						continue
					}
				}
				cx := math.Max(radius-localX-.5, localX+.5-(cardW-radius))
				cy := math.Max(radius-sy-.5, sy+.5-(float64(hh)-radius))
				a := 255
				if cx > 0 && cy > 0 {
					a = int(clamp(radius+.5-math.Hypot(cx, cy))*255 + .5)
				}
				for k := 0; k < 3; k++ {
					v := (int(hi[j+k]) + int(hi[j+4+k]) + int(hi[j+stride+k]) + int(hi[j+stride+4+k]) + 2) / 4
					lo[i+k] = byte(v * a / 255)
				}
				lo[i+3] = byte(a)
			}
		}
	}
	opacity := p.Opacity * openness
	blend := uint32(0x01000000) | uint32(clamp(opacity)*255)<<16
	size := point{w, hh}
	zero := point{}
	up("UpdateLayeredWindow", h, 0, 0, uintptr(unsafe.Pointer(&size)), out, uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	lastPaint = time.Now()
}
func repaint() {
	if wH != 0 {
		if !hiddenToTray && up("IsIconic", wH) == 0 {
			nativeTimer(16)
		}
		up("InvalidateRect", wH, 0, 0)
	}
}
func act(cmd string, v float64) {
	a := Action{Cmd: cmd, Value: v}
	if demo {
		demoAction(a)
	} else {
		enqueueAction(a)
	}
	pressControl = cmd
	pressAt = time.Now()
	repaint()
	up("UpdateWindow", wH)
}
func minimizeNative() {
	saveNativePosition()
	if up("IsIconic", wH) != 0 || !closingAt.IsZero() {
		return
	}
	if !currentPrefs().Animation {
		up("ShowWindow", wH, 6)
		return
	}
	closingAt = time.Now()
	repaint()
}
func raiseNative() {
	if !hiddenToTray && !popupOpen && up("IsIconic", wH) == 0 && up("IsWindowVisible", wH) != 0 {
		// HWND_TOPMOST, SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE | SWP_NOOWNERZORDER.
		pos.Call(wH, ^uintptr(0), 0, 0, 0, 0, 0x213)
		lastRaise = time.Now()
	}
}
func applyNative(p Prefs, initial bool) {
	if p.Compact {
		windowW = 400
	} else {
		windowW = 440
	}
	windowHeight = 134
	var rr rect
	getrect.Call(wH, uintptr(unsafe.Pointer(&rr)))
	x, y := rr.L, rr.T
	if initial {
		if v, ok := bounds(wH); ok {
			x = v.Work.L + (v.Work.R-v.Work.L-dp(windowW))/2
			y = v.Work.B - dp(windowHeight) - 10
		}
		x, y = restoreNativePosition(p, x, y)
	}
	after := ^uintptr(0)
	pos.Call(wH, after, uintptr(x), uintptr(y), uintptr(dp(totalWidth())), uintptr(dp(windowHeight)), 0x10)
	repaint()
}
func settingsNative() {
	p := currentPrefs()
	menu := up("CreatePopupMenu")
	add := func(id uintptr, s string, on bool) {
		f := uintptr(0)
		if on {
			f = 8
		}
		up("AppendMenuW", menu, f, id, ptr(wide(s)))
	}
	up("AppendMenuW", menu, 0xA, 0, ptr(wide("Always on top • Spotify monitor")))
	add(4, "Compact width", p.Compact)
	add(6, "Opacity (cycle)", false)
	add(8, "Animations", p.Animation)
	add(9, "Online cover lookup (Apple / MusicBrainz)", p.OnlineCover)
	up("AppendMenuW", menu, 0x800, 0, 0)
	add(7, "Exit MusicBar", false)
	var pt point
	up("GetCursorPos", uintptr(unsafe.Pointer(&pt)))
	up("SetForegroundWindow", wH)
	popupOpen = true
	r := up("TrackPopupMenu", menu, 0x100|2, uintptr(pt.X), uintptr(pt.Y), 0, wH, 0)
	popupOpen = false
	up("DestroyMenu", menu)
	switch r {
	case 4:
		p.Compact = !p.Compact
	case 6:
		p.Opacity -= .1
		if p.Opacity < .6 {
			p.Opacity = 1
		}
	case 8:
		p.Animation = !p.Animation
	case 9:
		p.OnlineCover = !p.OnlineCover
	case 7:
		exitNative()
		return
	default:
		return
	}
	mu.Lock()
	prefs = p
	savePrefs()
	mu.Unlock()
	applyNative(p, false)
}
func mouseXY(l uintptr) (int32, int32) {
	return int32(float64(int16(l&65535)) / scale), int32(float64(int16((l>>16)&65535)) / scale)
}
func mouseDown(x, y int32) {
	if lyricsOpen && x >= panelX() && x < panelX()+lyricsWidth {
		// Lyrics are toggled only by the player button; the text has no invisible close target.
		return
	}
	x -= playerX()
	m, _ := snapshot()
	if y < 29 {
		if x >= windowW-29 {
			hideNativeTray(true)
		} else if x >= windowW-55 {
			minimizeNative()
		} else if x >= windowW-83 {
			settingsNative()
		} else if x >= windowW-145 {
			toggleNativeLyrics()
		} else {
			up("ReleaseCapture")
			up("SendMessageW", wH, 0xa1, 2, 0)
		}
		return
	}
	if y >= 34 && y <= 73 && x >= windowW-106 {
		if x < windowW-76 {
			act("previous", 0)
		} else if x < windowW-38 {
			act("toggle", 0)
		} else {
			act("next", 0)
		}
		return
	}
	if y >= 72 && y <= 92 && x >= 108 && x <= windowW-145 && m.Duration > 0 {
		dragMode = "seek"
		dragValue = clamp(float64(x-112) / float64(windowW-260))
		up("SetCapture", wH)
	} else if y >= 99 && x >= 39 && x <= 132 && m.Volume != nil {
		dragMode = "volume"
		dragValue = clamp(float64(x-44) / 83)
		lastDragVolume = -1
		sendDragVolume(true)
		up("SetCapture", wH)
	}
	repaint()
}
func sendDragVolume(force bool) {
	if !force && (time.Since(lastDragSent) < 30*time.Millisecond || math.Abs(dragValue-lastDragVolume) < .004) {
		return
	}
	a := Action{Cmd: "volume", Value: dragValue}
	if demo {
		demoAction(a)
	} else if !enqueueAction(a) {
		return
	}
	lastDragSent = time.Now()
	lastDragVolume = dragValue
}
func wndProc(h uintptr, message uint32, w, l uintptr) uintptr {
	if taskbarCreated != 0 && message == taskbarCreated {
		trayReady = false
		addTray()
		return 0
	}
	switch message {
	case trayMessage:
		switch uint32(l) {
		case 0x0202:
			toggleTrayWidget()
		case 0x0205, 0x007b:
			trayMenu()
		}
		return 0
	case activateMessage:
		showNativeTray()
		return 0
	case 0x0232: // WM_EXITSIZEMOVE: persist the player anchor after dragging.
		saveNativePosition()
		return 0
	case 0x000f:
		paintNative(h)
		return 0
	case 0x0014:
		return 1
	case 0x0201:
		x, y := mouseXY(l)
		mouseDown(x, y)
		return 0
	case 0x0200:
		hoverX, hoverY = mouseXY(l)
		hoverX -= playerX()
		repaint()
		var tr = struct {
			Size, Flags uint32
			H           uintptr
			Hover       uint32
		}{uint32(unsafe.Sizeof(struct {
			Size, Flags uint32
			H           uintptr
			Hover       uint32
		}{})), 2, h, 0}
		up("TrackMouseEvent", uintptr(unsafe.Pointer(&tr)))
		if dragMode != "" {
			x, _ := mouseXY(l)
			x -= playerX()
			if dragMode == "seek" {
				dragValue = clamp(float64(x-112) / float64(windowW-260))
			} else {
				dragValue = clamp(float64(x-44) / 83)
				sendDragVolume(false)
			}
			repaint()
		}
		return 0
	case 0x02a3:
		hoverX, hoverY = -1, -1
		repaint()
		return 0
	case 0x0005:
		if w == 1 {
			releaseFrameSurfaces()
			setMediaQuiet(true)
			nativeTimer(1000)
			wasMinimized = true
			closingAt = time.Time{}
		} else if wasMinimized {
			setMediaQuiet(hiddenToTray)
			if !hiddenToTray {
				nativeTimer(16)
			}
			wasMinimized = false
			closingAt = time.Time{}
			shownAt = time.Now()
			repaint()
		}
		return 0
	case 0x0112: // taskbar / keyboard minimize and restore
		if w&0xfff0 == 0xf020 {
			minimizeNative()
			return 0
		}
		if w&0xfff0 == 0xf120 {
			closingAt = time.Time{}
		}

	case 0x0202:
		if dragMode != "" {
			cmd := dragMode
			if cmd == "volume" {
				x, _ := mouseXY(l)
				x -= playerX()
				dragValue = clamp(float64(x-44) / 83)
				sendDragVolume(true)
			}
			v := dragValue
			dragMode = ""
			up("ReleaseCapture")
			if cmd == "seek" {
				m, _ := snapshot()
				v *= m.Duration
			}
			if cmd != "volume" {
				act(cmd, v)
			} else {
				repaint()
			}
		}
		return 0
	case 0x0215:
		if dragMode == "volume" {
			sendDragVolume(true)
		}
		dragMode = ""
		return 0
	case 0x0205:
		settingsNative()
		return 0
	case 0x0113:
		pollSpotifyPresence()
		if hiddenToTray {
			return 0
		}
		if dragMode == "volume" {
			sendDragVolume(false)
		}
		p := currentPrefs()
		if up("IsIconic", h) != 0 {
			return 0
		}
		if !closingAt.IsZero() && time.Since(closingAt) >= 230*time.Millisecond {
			if hideAfterAnimation {
				finishTrayHide()
			} else {
				closingAt = time.Time{}
				up("ShowWindow", h, 6)
			}
			return 0
		}
		f, _, _ := foreground.Call()
		if f != lastForeground || time.Since(lastRaise) > 750*time.Millisecond {
			raiseNative()
			lastForeground = f
		}
		m, _ := snapshot()
		animating := !closingAt.IsZero() || time.Since(shownAt) < 340*time.Millisecond || time.Since(pressAt) < 320*time.Millisecond || time.Since(trackChangedAt) < 320*time.Millisecond || time.Since(artChangedAt) < 300*time.Millisecond || (lyricsOpen && time.Since(lyricLineChanged) < 240*time.Millisecond)
		for _, v := range hoverAmount {
			if v > .01 && v < .99 {
				animating = true
				break
			}
		}
		// Refresh animation at ~60 Hz, audio/progress at ~30 Hz, idle only when needed.
		// Keep the same 16ms transition timer and 30ms playback cadence.
		// Only a completely settled, paused/empty widget can sleep longer.
		if !p.Animation {
			animating = false
		}
		settling := p.Animation && !m.Playing && (math.Abs(paintedVolume-level(m.Volume)) > .001 || math.Abs(paintedPosition-positionRatio(m)) > .001 || math.Abs(smoothPeak-peakLevel(m)) > .001)
		if animating || dragMode != "" || (p.Animation && m.Playing) {
			nativeTimer(16)
			if animating || dragMode != "" || time.Since(lastPaint) >= 30*time.Millisecond {
				repaint()
			}
		} else if time.Since(lastPaint) > 180*time.Millisecond {
			dirty := settling || !sameVisualMedia(m, lastPaintedMedia) || p != lastPaintedPrefs
			if m.Art == "" || m.Art == rejectedArt {
				requestCover(m, p)
				dirty = dirty || getCover(m, p) != lastPaintedCover
			}
			if lyricsOpen {
				l := getLyrics(m)
				dirty = dirty || !sameLyricsResult(l, lastPaintedLyrics)
			}
			if dirty {
				repaint()
			} else {
				nativeTimer(100)
			}
		}
		return 0
	case 0x0010:
		if shutdownRequested {
			up("DestroyWindow", h)
		} else {
			hideNativeTray(true)
		}
		return 0
	case 0x0002:
		deleteTray()
		up("PostQuitMessage", 0)
		return 0
	}
	return up("DefWindowProcW", h, uintptr(message), w, l)
}
func nativeDesktop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// One tray icon and one player window per interactive Windows session.
	mutex, _, err := k32.NewProc("CreateMutexW").Call(0, 0, ptr(wide(`Local\MusicBar.Native.Singleton`)))
	if mutex != 0 {
		defer k32.NewProc("CloseHandle").Call(mutex)
	}
	if mutex != 0 && err == syscall.Errno(183) {
		if other := up("FindWindowW", ptr(wide("MusicBarNativeWidget")), 0); other != 0 {
			up("PostMessageW", other, activateMessage, 0, 0)
		}
		return
	}
	taskbarCreated = uint32(up("RegisterWindowMessageW", ptr(wide("TaskbarCreated"))))
	up("SetProcessDPIAware")
	dc := up("GetDC", 0)
	dpi := gp("GetDeviceCaps", dc, 88)
	up("ReleaseDC", 0, dc)
	if dpi >= 96 && dpi <= 384 {
		scale = float64(dpi) / 96
	}
	renderScale = scale * 2
	fontNormal = font(12, 400)
	fontTitle = font(16, 650)
	fontSmall = font(11, 400)
	renderScale = scale
	defer func() {
		for _, f := range []uintptr{fontNormal, fontTitle, fontSmall} {
			gp("DeleteObject", f)
		}
	}()
	instance, _, _ := k32.NewProc("GetModuleHandleW").Call(0)
	iconHandle = up("LoadImageW", instance, 101, 1, 0, 0, 0x40)
	if iconHandle == 0 {
		b, _ := assets.ReadFile("icon.ico")
		p := filepath.Join(profile, "icon.ico")
		_ = os.WriteFile(p, b, 0600)
		iconHandle = up("LoadImageW", 0, ptr(wide(p)), 1, 0, 0, 0x10|0x40)
	}
	shell.NewProc("SetCurrentProcessExplicitAppUserModelID").Call(ptr(wide("MusicBar.Desktop.Player")))
	class := wide("MusicBarNativeWidget")
	wc := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: syscall.NewCallback(wndProc), Instance: instance, Icon: iconHandle, SmallIcon: iconHandle, Cursor: up("LoadCursorW", 0, 32512), Class: class}
	if up("RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		fatal(fmt.Errorf("Could not register MusicBar window"))
		return
	}
	wH = up("CreateWindowExW", 0x00040000|0x00080000|0x00000008, ptr(class), ptr(wide("MusicBar")), 0x80000000|0x00080000|0x00020000, 100, 100, uintptr(dp(windowW)), uintptr(dp(windowHeight)), 0, 0, instance, 0)
	if wH == 0 {
		fatal(fmt.Errorf("Could not create MusicBar window"))
		return
	}
	up("SendMessageW", wH, 0x80, 0, iconHandle)
	up("SendMessageW", wH, 0x80, 1, iconHandle)
	applyNative(currentPrefs(), true)
	shownAt = time.Now()
	// Start hidden when Spotify is not open, without flashing the widget.
	hiddenToTray = true
	if addTray() {
		pollSpotifyPresence()
	} else {
		showNativeTray() // never leave an inaccessible background process
	}
	interval := uintptr(16)
	if hiddenToTray {
		interval = 1000
	}
	setMediaQuiet(hiddenToTray)
	nativeTimer(interval)
	var m winMessage
	for {
		v := int32(up("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0))
		if v <= 0 {
			break
		}
		up("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		up("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
	up("KillTimer", wH, 1)
	releaseFrameSurfaces()
}
