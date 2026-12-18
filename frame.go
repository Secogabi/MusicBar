package main

import "math"

// The steady-state mask uses exactly the same sample positions and rounded
// coverage as the animated compositor. Rebuild only for a layout/DPI change.
func roundedFrameMask(w, h, px, pw, lx, lw int, radius float64) []byte {
	mask := make([]byte, w*h)
	for y := 0; y < h; y++ {
		cy := math.Max(radius-float64(y)-.5, float64(y)+.5-(float64(h)-radius))
		for x := 0; x < w; x++ {
			local, cw := x-px, pw
			if local < 0 || local >= cw {
				if lx < 0 {
					continue
				}
				local, cw = x-lx, lw
				if local < 0 || local >= cw {
					continue
				}
			}
			cx := math.Max(radius-float64(local)-.5, float64(local)+.5-(float64(cw)-radius))
			a := 255
			if cx > 0 && cy > 0 {
				a = int(unit(radius+.5-math.Hypot(cx, cy))*255 + .5)
			}
			mask[y*w+x] = byte(a)
		}
	}
	return mask
}

// Reuse the 2x supersampled source; average the same four pixels as before.
// No floating-point transforms or corner-distance calculations per steady frame.
func compositeSettled(lo, hi, mask []byte, w, h int) {
	stride := w * 8
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			n := y*w + x
			i := n * 4
			j := y*2*stride + x*8
			a := int(mask[n])
			if a == 0 {
				lo[i] = 0
				lo[i+1] = 0
				lo[i+2] = 0
				lo[i+3] = 0
				continue
			}
			for k := 0; k < 3; k++ {
				v := (int(hi[j+k]) + int(hi[j+4+k]) + int(hi[j+stride+k]) + int(hi[j+stride+4+k]) + 2) / 4
				if a != 255 {
					v = v * a / 255
				}
				lo[i+k] = byte(v)
			}
			lo[i+3] = byte(a)
		}
	}
}
func level(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}
func positionRatio(m Media) float64 {
	if m.Duration <= 0 {
		return 0
	}
	return m.Position / m.Duration
}
func peakLevel(m Media) float64 {
	if !m.Playing {
		return 0
	}
	return unit(level(m.Peak))
}
func sameLyricsResult(a, b Lyrics) bool {
	if a.Status != b.Status || len(a.Lines) != len(b.Lines) {
		return false
	}
	if len(a.Lines) == 0 || &a.Lines[0] == &b.Lines[0] {
		return true
	}
	for i := range a.Lines {
		if a.Lines[i] != b.Lines[i] {
			return false
		}
	}
	return true
}
