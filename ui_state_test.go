package main

import (
	"testing"
	"time"
)

func TestOptimisticToggleAndReconcile(t *testing.T) {
	pendingToggleUntil = time.Time{}
	defer func() { pendingToggleUntil = time.Time{}; state = Media{} }()
	m := Media{Title: "A", Artist: "B", Player: "Spotify", Playing: true, Duration: 200, Position: 20}
	update(m)
	if !enqueueAction(Action{Cmd: "toggle"}) {
		t.Fatal("queue unavailable")
	}
	<-calls
	if state.Playing {
		t.Fatal("pause was not immediate")
	}
	update(m)
	if state.Playing {
		t.Fatal("stale read reverted pause")
	}
	m.Playing = false
	update(m)
	if state.Playing || !pendingToggleUntil.IsZero() {
		t.Fatal("pause was not confirmed")
	}
	if !enqueueAction(Action{Cmd: "toggle"}) {
		t.Fatal("queue unavailable")
	}
	<-calls
	pendingToggleUntil = time.Now().Add(-time.Second)
	update(m)
	if state.Playing {
		t.Fatal("failed action did not reconcile")
	}
}
func TestNormalizeTrack(t *testing.T) {
	if normalizeTrack("Skyfall (Live)") != "skyfalllive" {
		t.Fatal("unexpected normalization")
	}
	if normalizeTrack("Skyfall") == normalizeTrack("Skyfall (Live)") {
		t.Fatal("versions must not match")
	}
}
