package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCoverMigration(t *testing.T) {
	p := migrateCoverPrefs(Prefs{OnlineCover: false})
	if !p.OnlineCover || p.CoverDefaultVersion != 1 {
		t.Fatal("old version not migrated")
	}
	p.OnlineCover = false
	if migrateCoverPrefs(p).OnlineCover {
		t.Fatal("new opt-out not respected")
	}
}
func TestCoverMatching(t *testing.T) {
	m := Media{Title: "Canção (feat. Ana)", Artist: "João, Ana", Album: "Original"}
	if matchScore(m, "Cancao", "Joao & Ana", "Original") <= 0 {
		t.Fatal("feature/diacritic match")
	}
	if matchScore(m, "Canção (Live)", "João", "Original") != 0 {
		t.Fatal("wrong version matched")
	}
	if matchScore(m, "Canção", "Outra pessoa", "Original") != 0 {
		t.Fatal("wrong artist matched")
	}
	if matchScore(m, "Canção (feat. Ana)", "João, Ana", "Original") <= matchScore(m, "Canção (feat. Ana)", "João, Ana", "Compilation") {
		t.Fatal("album not preferred")
	}
}
func TestVolumeLatestWinsAndReconcile(t *testing.T) {
	defer func() {
		pendingVolumeUntil = time.Time{}
		state = Media{}
		select {
		case <-volumeCalls:
		default:
		}
	}()
	v := .9
	m := Media{Title: "A", Player: "Spotify", Volume: &v}
	update(m)
	for i := 0; i < 100; i++ {
		if !enqueueAction(Action{Cmd: "volume", Value: float64(i) / 100}) {
			t.Fatal("volume not accepted")
		}
	}
	if len(volumeCalls) != 1 {
		t.Fatal("queue grew")
	}
	a := <-volumeCalls
	if a.Value != .99 {
		t.Fatal("old value queued")
	}
	update(m)
	if *state.Volume != .99 {
		t.Fatal("stale poll overrode drag")
	}
	v = .99
	update(m)
	if !pendingVolumeUntil.IsZero() {
		t.Fatal("real value not acknowledged")
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCatalogFallback(t *testing.T) {
	old := coverClient
	defer func() { coverClient = old; appleLast = time.Time{}; mbLast = time.Time{} }()
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var paths []string
	coverClient = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Hostname()+r.URL.Query().Get("country"))
		status := 200
		var b []byte
		switch r.URL.Hostname() {
		case "itunes.apple.com":
			b = []byte(`{"results":[{"trackName":"Same title","artistName":"Wrong artist","artworkUrl100":"https://test.mzstatic.com/cover.jpg"}]}`)
		case "musicbrainz.org":
			b = []byte(`{"recordings":[{"title":"Same title","artist-credit":[{"name":"Right artist"}],"releases":[{"id":"11111111-2222-3333-4444-555555555555","title":"Album","status":"Official"}]}]}`)
		case "coverartarchive.org":
			b = pngBytes.Bytes()
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(b)), Header: make(http.Header)}, nil
	})}
	got := lookupCover(context.Background(), Media{Title: "Same title", Artist: "Right artist", Album: "Album"})
	if !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatal("no fallback image")
	}
	if strings.Join(paths, ",") != "itunes.apple.comBR,itunes.apple.comUS,musicbrainz.org,coverartarchive.org" {
		t.Fatalf("unexpected calls %v", paths)
	}
}
