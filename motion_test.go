package main

import "testing"

func TestDisplayPolicy(t *testing.T) {
	p := displayPolicy(Prefs{AutoHide: true, AutoOpen: true, Topmost: false, Compact: true, Opacity: .8, Animation: true, OnlineCover: true})
	if !p.Topmost || p.AutoHide || p.AutoOpen || !p.Compact || !p.Animation || !p.OnlineCover || p.Opacity != .8 {
		t.Fatalf("unexpected policy: %+v", p)
	}
}
func TestMotion(t *testing.T) {
	for _, curve := range []func(float64) float64{easeOut, easeInOut} {
		if curve(-1) != 0 || curve(0) != 0 || curve(1) != 1 || curve(2) != 1 {
			t.Fatal("endpoints")
		}
		previous := 0.0
		for i := 0; i <= 100; i++ {
			v := curve(float64(i) / 100)
			if v < previous || v < 0 || v > 1 {
				t.Fatal("invalid motion curve")
			}
			previous = v
		}
	}
}
