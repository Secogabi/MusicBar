package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestRemasterMatching(t *testing.T) {
	m := Media{Title: "Canção - 2011 Remaster", Artist: "João, Ana", Album: "Album"}
	if matchScore(m, "Cancao (Remastered 2011)", "João & Ana", "Album") == 0 {
		t.Fatal("remaster alias not matched")
	}
	if matchScore(m, "Canção (Live)", "João", "Album") != 0 {
		t.Fatal("different recording matched")
	}
	if albumScore(m, "Wrong artist", "Album") != 0 || albumScore(m, "João", "Other album") != 0 {
		t.Fatal("incorrect album accepted")
	}
}
func TestAlbumFallback(t *testing.T) {
	old := coverClient
	defer func() { coverClient = old; appleLast = time.Time{}; mbLast = time.Time{} }()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	coverClient = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var data []byte
		switch r.URL.Hostname() {
		case "itunes.apple.com":
			if r.URL.Query().Get("entity") == "album" {
				data = []byte(`{"results":[{"artistName":"Other","collectionName":"Album","artworkUrl100":"https://test.mzstatic.com/wrong"},{"artistName":"Artist","collectionName":"Album","artworkUrl100":"http://test.mzstatic.com/correct"}]}`)
			} else {
				data = []byte(`{"results":[]}`)
			}
		case "musicbrainz.org":
			data = []byte(`{"recordings":[]}`)
		case "test.mzstatic.com":
			if r.URL.Path == "/correct" && r.URL.Scheme == "https" {
				data = buf.Bytes()
			} else {
				t.Error("incorrect artwork request")
				status = 404
			}
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})}
	if got := lookupCover(context.Background(), Media{Title: "Missing track", Artist: "Artist", Album: "Album"}); got == "" {
		t.Fatal("no album fallback")
	}
}
func TestCorruptArtworkRejected(t *testing.T) {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if imageData(b.Bytes()) == "" || imageData(b.Bytes()[:35]) != "" {
		t.Fatal("invalid validation")
	}
}
