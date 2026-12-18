package main

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand"
	"testing"
	"time"
)

// Reference implementation from v0.9.1, with fully expanded geometry.
func legacySettled(lo, hi []byte, w, h, px, pw, lx, lw int, radius float64) {
	clear(lo)
	stride := w * 8
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			sx, sy := float64(x), float64(y)
			xx, yy := int(sx+.5), int(sy+.5)
			j := (yy*2*w*2 + xx*2) * 4
			localX := sx - float64(px)
			cardW := float64(pw)
			if localX < -.5 || localX >= cardW-.5 {
				if lx < 0 {
					continue
				}
				localX = sx - float64(lx)
				cardW = float64(lw)
				if localX < -.5 || localX >= cardW-.5 {
					continue
				}
			}
			cx := math.Max(radius-localX-.5, localX+.5-(cardW-radius))
			cy := math.Max(radius-sy-.5, sy+.5-(float64(h)-radius))
			a := 255
			if cx > 0 && cy > 0 {
				a = int(unit(radius+.5-math.Hypot(cx, cy))*255 + .5)
			}
			for k := 0; k < 3; k++ {
				v := (int(hi[j+k]) + int(hi[j+4+k]) + int(hi[j+stride+k]) + int(hi[j+stride+4+k]) + 2) / 4
				lo[i+k] = byte(v * a / 255)
			}
			lo[i+3] = byte(a)
		}
	}
}
func TestCompositorPixelParity(t *testing.T) {
	for _, v := range []struct {
		w, h, px, pw, lx, lw int
		r                    float64
	}{{400, 134, 0, 400, -1, 0, 13}, {730, 134, 0, 400, 408, 322, 13}, {730, 134, 330, 400, 0, 322, 13}, {1095, 201, 495, 600, 0, 483, 20}, {548, 168, 0, 548, -1, 0, 16}} {
		hi := make([]byte, v.w*v.h*16)
		rand.New(rand.NewSource(42)).Read(hi)
		a, b := make([]byte, v.w*v.h*4), make([]byte, v.w*v.h*4)
		legacySettled(a, hi, v.w, v.h, v.px, v.pw, v.lx, v.lw, v.r)
		mask := roundedFrameMask(v.w, v.h, v.px, v.pw, v.lx, v.lw, v.r)
		for i := range b {
			b[i] = 255
		}
		compositeSettled(b, hi, mask, v.w, v.h)
		if !bytes.Equal(a, b) {
			t.Fatalf("pixel mismatch at %dx%d", v.w, v.h)
		}
	}
}
func TestArtworkPacketReuse(t *testing.T) {
	previous := Media{Title: "A", Artist: "B", Album: "C", Player: "Spotify", Art: "data:image/png;base64,abc"}
	var p mediaPacket
	if e := json.Unmarshal([]byte(`{"title":"A","artist":"B","album":"C","player":"Spotify","artUnchanged":true}`), &p); e != nil {
		t.Fatal(e)
	}
	if unpackMedia(p, previous).Art != previous.Art {
		t.Fatal("unchanged artwork lost")
	}
	p.Title = "New"
	if unpackMedia(p, previous).Art != "" {
		t.Fatal("stale artwork leaked to new track")
	}
	p.Title = "A"
	p.ArtUnchanged = false
	if unpackMedia(p, previous).Art != "" {
		t.Fatal("explicit missing art not respected")
	}
	p.Art = "new"
	if unpackMedia(p, previous).Art != "new" {
		t.Fatal("new artwork lost")
	}
}
func TestMediaCadence(t *testing.T) {
	if mediaReadInterval(false) != 450*time.Millisecond || mediaReadInterval(true) != 2*time.Second {
		t.Fatal("wrong cadence")
	}
}
func TestSameLyricsResult(t *testing.T) {
	a := Lyrics{Status: "ok", Lines: []LyricLine{{1, "a"}}}
	b := Lyrics{Status: "ok", Lines: []LyricLine{{1, "a"}}}
	if !sameLyricsResult(a, b) {
		t.Fatal("identical results differ")
	}
	b.Lines[0].Text = "b"
	if sameLyricsResult(a, b) {
		t.Fatal("changed line ignored")
	}
}
func BenchmarkComposite(b *testing.B) {
	const w, h = 400, 134
	hi, lo := make([]byte, w*h*16), make([]byte, w*h*4)
	rand.New(rand.NewSource(42)).Read(hi)
	mask := roundedFrameMask(w, h, 0, w, -1, 0, 13)
	b.Run("previous", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			legacySettled(lo, hi, w, h, 0, w, -1, 0, 13)
		}
	})
	b.Run("optimized", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			compositeSettled(lo, hi, mask, w, h)
		}
	})
}
