package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLRC(t *testing.T) {
	l := parseLRC("[offset:100]\n[00:02.50][00:07.00]Second\n[00:01.1]First\n[ar:Demo]\n[00:08.00]\n")
	if len(l) != 4 || l[0].Text != "First" || abs(l[1].At-2.4) > .00001 || l[2].Text != "Second" || l[3].Text != "" {
		t.Fatalf("%+v", l)
	}
	for _, v := range []struct {
		pos  float64
		want int
	}{{0, -1}, {1.01, 0}, {3, 1}, {7, 2}, {10, 3}} {
		if i := lyricIndex(l, v.pos); i != v.want {
			t.Fatalf("%v: %v", v, i)
		}
	}
}
func TestLyricsSearchFallback(t *testing.T) {
	old := lyricsClient
	defer func() { lyricsClient = old; lyricsNextRequest = time.Time{} }()
	var calls []string
	lyricsClient = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		status := 200
		body := `[{"trackName":"Demo","artistName":"Wrong","duration":100,"syncedLyrics":"[00:01.00]Wrong"},{"trackName":"Demo","artistName":"Artist","duration":100,"syncedLyrics":"[00:01.00]Right"}]`
		if r.URL.Path == "/api/get" {
			status = 404
			body = "{}"
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	l := lookupLyrics(context.Background(), Media{Title: "Demo", Artist: "Artist", Duration: 100})
	if len(l.Lines) != 1 || l.Lines[0].Text != "Right" || len(calls) != 2 {
		t.Fatalf("%+v %v", l, calls)
	}
}
func TestLyricsMatchDuration(t *testing.T) {
	m := Media{Title: "Demo", Artist: "Artist", Duration: 100}
	if lyricMatch(m, lrcRecord{Title: "Demo", Artist: "Artist", Duration: 110}) != 0 {
		t.Fatal("wrong version")
	}
	if lyricMatch(m, lrcRecord{Title: "Demo", Artist: "Artist", Duration: 101}) == 0 {
		t.Fatal("valid match rejected")
	}
}

func TestLyricCursorRejectsTinyJitterAndAllowsSeeks(t *testing.T) {
	lines := []LyricLine{{0, "first"}, {10, "second"}, {20, "third"}}
	var c lyricCursor
	for _, step := range []struct {
		key  string
		pos  float64
		play bool
		want int
	}{
		{"a", 9.9, true, 0},
		{"a", 10.1, true, 1},
		{"a", 9.95, true, 1}, // tiny correction must not flash first line
		{"a", 15, true, 1},
		{"a", 4, true, 0},      // real backward seek
		{"a", 21, true, 2},     // real forward seek
		{"a", 19.95, false, 1}, // paused authoritative position
		{"b", 0, true, 0},      // another edition or song resets the clock
	} {
		if got := c.index(step.key, lines, step.pos, step.play); got != step.want {
			t.Fatalf("%+v got %d", step, got)
		}
	}
}

func TestLyricSlotsOnlyShowActualText(t *testing.T) {
	lines := []LyricLine{{5, "first"}, {10, ""}, {15, "last"}}
	a, b, c := lyricTexts(lines, -1)
	if a != "" || b != "" || c != "first" {
		t.Fatal(a, b, c)
	}
	a, b, c = lyricTexts(lines, 1)
	if a != "first" || b != "" || c != "last" {
		t.Fatal(a, b, c)
	}
	a, b, c = lyricTexts(lines, 2)
	if a != "" || b != "last" || c != "" {
		t.Fatal(a, b, c)
	}
}

func TestLyricsKeyDifferentEditions(t *testing.T) {
	m := Media{Title: "A", Artist: "B", Album: "C", Duration: 100}
	other := m
	other.Album = "D"
	if lyricKey(m) == lyricKey(other) {
		t.Fatal("edition collision")
	}
	other = m
	other.Duration = 110
	if lyricKey(m) == lyricKey(other) {
		t.Fatal("duration collision")
	}
}

func TestPositionSampleExcludesDelayedArtwork(t *testing.T) {
	now := time.Now()
	m := Media{Playing: true, Position: 20, Duration: 100}
	at := now.Add(-2 * time.Second)
	if got := mediaAt(m, at, now).Position; got != 22 {
		t.Fatal(got)
	}
	m.Playing = false
	if got := mediaAt(m, at, now).Position; got != 20 {
		t.Fatal(got)
	}
	if got := packetTime(at.UnixMilli(), now); abs(got.Sub(at).Seconds()) > .001 {
		t.Fatal(got)
	}
	if got := packetTime(now.Add(time.Hour).UnixMilli(), now); !got.Equal(now) {
		t.Fatal(got)
	}
}

func TestSeekDoesNotRevertToStalePosition(t *testing.T) {
	defer func() { pendingSeekUntil = time.Time{}; state = Media{} }()
	m := Media{Title: "A", Artist: "B", Player: "Spotify", Position: 15, Duration: 150}
	update(m)
	if !enqueueAction(Action{Cmd: "seek", Value: 90}) {
		t.Fatal("seek not queued")
	}
	<-calls
	update(m)
	if state.Position != 90 {
		t.Fatalf("stale poll reverted seek: %v", state.Position)
	}
	m.Position = 90
	update(m)
	if !pendingSeekUntil.IsZero() {
		t.Fatal("seek not confirmed")
	}
	m.Position = 10
	update(m)
	if state.Position != 10 {
		t.Fatal("external seek ignored")
	}
}
