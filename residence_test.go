package main

import "testing"

func TestSpotifyPresenceTransitions(t *testing.T) {
	var s presenceState
	for i, step := range []struct {
		running bool
		want    presenceChange
	}{
		{false, presenceHide}, {false, presenceUnchanged}, {true, presenceShow},
		{true, presenceUnchanged}, // manual hide while Spotify remains open stays hidden
		{true, presenceUnchanged}, {false, presenceHide}, {false, presenceUnchanged}, {true, presenceShow},
	} {
		if got := s.observe(step.running); got != step.want {
			t.Fatalf("step %d got %v want %v", i, got, step.want)
		}
	}
	var initial presenceState
	if initial.observe(true) != presenceShow {
		t.Fatal("Spotify already open at launch must show")
	}
}
func TestRestorePosition(t *testing.T) {
	for _, c := range []struct{ x, y, w, h, l, t, r, b, wantX, wantY int32 }{
		{500, 600, 400, 134, 0, 0, 1920, 1040, 500, 600},
		{1900, 1040, 400, 134, 0, 0, 1920, 1040, 1520, 906},
		{-1800, 80, 400, 134, -1920, 0, 0, 1040, -1800, 80},
		{-1800, 80, 400, 134, 0, 0, 1920, 1040, 0, 80},
		{10, 20, 730, 134, 0, 0, 640, 100, 0, 0},
	} {
		x, y := clampOrigin(c.x, c.y, c.w, c.h, c.l, c.t, c.r, c.b)
		if x != c.wantX || y != c.wantY {
			t.Fatalf("%+v got %d,%d", c, x, y)
		}
	}
}
