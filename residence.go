package main

// Spotify presence drives automatic visibility only on transitions. A manual
// minimize/hide is not undone by the next poll while Spotify remains open.
type presenceState struct{ known, running bool }
type presenceChange uint8

const (
	presenceUnchanged presenceChange = iota
	presenceShow
	presenceHide
)

func (s *presenceState) observe(running bool) presenceChange {
	if s.known && s.running == running {
		return presenceUnchanged
	}
	s.known, s.running = true, running
	if running {
		return presenceShow
	}
	return presenceHide
}

func clampOrigin(x, y, w, h, l, t, r, b int32) (int32, int32) {
	maxX, maxY := r-w, b-h
	if maxX < l {
		maxX = l
	}
	if maxY < t {
		maxY = t
	}
	if x < l {
		x = l
	}
	if x > maxX {
		x = maxX
	}
	if y < t {
		y = t
	}
	if y > maxY {
		y = maxY
	}
	return x, y
}
