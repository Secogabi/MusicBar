package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LyricLine struct {
	At   float64 `json:"at"`
	Text string  `json:"text"`
}
type Lyrics struct {
	Lines  []LyricLine `json:"lines"`
	Status string      `json:"status"`
}

var lrcStamp = regexp.MustCompile(`^\[(\d{1,4}):(\d{2})(?:[.:](\d{1,3}))?\]`)
var lrcOffset = regexp.MustCompile(`(?mi)^\[offset:([+-]?\d+)\]`)

func parseLRC(s string) []LyricLine {
	var lines []LyricLine
	offset := 0.0
	if m := lrcOffset.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		offset = float64(n) / 1000
	}
	for _, row := range strings.Split(s, "\n") {
		row = strings.TrimSpace(strings.TrimPrefix(row, "\ufeff"))
		var times []float64
		for {
			m := lrcStamp.FindStringSubmatch(row)
			if m == nil {
				break
			}
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			f := 0.0
			if m[3] != "" {
				f, _ = strconv.ParseFloat("0."+m[3], 64)
			}
			if sec < 60 {
				times = append(times, math.Max(0, float64(min*60+sec)+f-offset))
			}
			row = row[len(m[0]):]
		}
		if len(times) == 0 {
			continue
		}
		row = strings.TrimSpace(row)
		if len([]rune(row)) > 500 {
			row = string([]rune(row)[:500])
		}
		for _, t := range times {
			lines = append(lines, LyricLine{t, row})
			if len(lines) >= 2000 {
				break
			}
		}
		if len(lines) >= 2000 {
			break
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
	return lines
}
func lyricIndex(lines []LyricLine, pos float64) int {
	return sort.Search(len(lines), func(i int) bool { return lines[i].At > pos }) - 1
}

// A short backward position correction should not flash the previous lyric.
// Larger movements, including seeks and track changes, are accepted immediately.
type lyricCursor struct {
	key      string
	position float64
	playing  bool
	valid    bool
}

func (c *lyricCursor) index(key string, lines []LyricLine, position float64, playing bool) int {
	if c.valid && c.key == key && c.playing && playing && position < c.position && c.position-position <= .40 {
		position = c.position
	}
	*c = lyricCursor{key: key, position: position, playing: playing, valid: true}
	return lyricIndex(lines, position)
}
func lyricTexts(lines []LyricLine, i int) (prev, active, next string) {
	if i >= 0 && i < len(lines) {
		active = lines[i].Text
	}
	if i > 0 && i-1 < len(lines) {
		prev = lines[i-1].Text
	}
	if i+1 >= 0 && i+1 < len(lines) {
		next = lines[i+1].Text
	}
	return
}
func lyricKey(m Media) string {
	return fmt.Sprintf("%s\x00%s\x00%d", mediaKey(m), m.Album, int64(math.Round(m.Duration)))
}

type lrcRecord struct {
	Title        string  `json:"trackName"`
	Artist       string  `json:"artistName"`
	Album        string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Synced       string  `json:"syncedLyrics"`
	Plain        string  `json:"plainLyrics"`
	Instrumental bool    `json:"instrumental"`
}

var lyricsClient = &http.Client{Timeout: 7 * time.Second}
var lyricsNetwork sync.Mutex
var lyricsNextRequest time.Time

func lyricHTTP(ctx context.Context, endpoint string, q url.Values, dst any) (int, error) {
	lyricsNetwork.Lock()
	defer lyricsNetwork.Unlock()
	if wait := time.Until(lyricsNextRequest); wait > 0 {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(wait):
		}
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://lrclib.net/api/"+endpoint+"?"+q.Encode(), nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("User-Agent", "MusicBar/0.9.3 (desktop media widget)")
	req.Header.Set("Accept", "application/json")
	r, e := lyricsClient.Do(req)
	lyricsNextRequest = time.Now().Add(500 * time.Millisecond)
	if e != nil {
		return 0, e
	}
	defer r.Body.Close()
	if r.StatusCode == 429 || r.StatusCode == 503 {
		n, _ := strconv.Atoi(r.Header.Get("Retry-After"))
		if n < 2 {
			n = 2
		}
		lyricsNextRequest = time.Now().Add(time.Duration(n)*time.Second + time.Second)
	}
	if r.StatusCode != 200 {
		return r.StatusCode, nil
	}
	e = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(dst)
	return r.StatusCode, e
}
func lyricsFromRecord(r lrcRecord) Lyrics {
	if r.Instrumental {
		return Lyrics{Status: "Instrumental track"}
	}
	if l := parseLRC(r.Synced); len(l) > 0 {
		return Lyrics{Lines: l, Status: "Synced by LRCLIB"}
	}
	if r.Plain != "" {
		return Lyrics{Status: "No synchronized lyrics available"}
	}
	return Lyrics{Status: "Lyrics unavailable"}
}
func lyricMatch(m Media, r lrcRecord) int {
	if m.Duration > 0 && (r.Duration <= 0 || math.Abs(m.Duration-r.Duration) > 3) {
		return 0
	}
	return matchScore(m, r.Title, r.Artist, r.Album)
}
func lookupLyrics(ctx context.Context, m Media) Lyrics {
	q := url.Values{"track_name": {m.Title}, "artist_name": {m.Artist}}
	if m.Album != "" {
		q.Set("album_name", m.Album)
	}
	if m.Duration >= 1 && m.Duration <= 3600 {
		q.Set("duration", strconv.Itoa(int(math.Round(m.Duration))))
	}
	var r lrcRecord
	code, e := lyricHTTP(ctx, "get", q, &r)
	if e != nil || (code != 200 && code != 404) {
		return Lyrics{Status: "Lyrics service unavailable"}
	}
	if code == 200 && lyricMatch(m, r) > 0 {
		l := lyricsFromRecord(r)
		if len(l.Lines) > 0 || r.Instrumental {
			return l
		}
	}
	q.Del("album_name")
	q.Del("duration")
	var matches []lrcRecord
	code, e = lyricHTTP(ctx, "search", q, &matches)
	if e != nil || (code != 200 && code != 404) {
		return Lyrics{Status: "Lyrics service unavailable"}
	}
	best := 0
	var selected lrcRecord
	for _, v := range matches {
		s := lyricMatch(m, v)
		if s > 0 && len(parseLRC(v.Synced)) > 0 && (s > best || (s == best && m.Duration > 0 && math.Abs(m.Duration-v.Duration) < math.Abs(m.Duration-selected.Duration))) {
			best = s
			selected = v
		}
	}
	if best > 0 {
		return lyricsFromRecord(selected)
	}
	if r.Plain != "" && lyricMatch(m, r) > 0 {
		return lyricsFromRecord(r)
	}
	return Lyrics{Status: "Lyrics unavailable for this track"}
}

var lyricMu sync.Mutex
var lyricCurrent string
var lyricResult Lyrics
var lyricCancel context.CancelFunc
var lyricGeneration uint64
var lyricRetry time.Time

func stopLyrics() {
	lyricMu.Lock()
	defer lyricMu.Unlock()
	if lyricCancel != nil {
		lyricCancel()
	}
	lyricGeneration++
	lyricCurrent = ""
	lyricResult = Lyrics{}
	lyricRetry = time.Time{}
}
func getLyrics(m Media) Lyrics {
	if m.Title == "" || m.Artist == "" {
		stopLyrics()
		return Lyrics{Status: "Play a song to see its lyrics"}
	}
	if demo {
		return Lyrics{Status: "Demo lyrics (original sample)", Lines: []LyricLine{{0, "The city wakes in silver light"}, {80, "We follow where the night may go"}, {84, "A little spark becomes a glow"}, {90, "The morning finds us on our way"}, {96, "A new horizon comes into view"}}}
	}
	k := lyricKey(m)
	lyricMu.Lock()
	defer lyricMu.Unlock()
	if k == lyricCurrent && (lyricRetry.IsZero() || time.Now().Before(lyricRetry)) {
		return lyricResult
	}
	if lyricCancel != nil {
		lyricCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	lyricCancel = cancel
	lyricGeneration++
	g := lyricGeneration
	lyricCurrent = k
	lyricRetry = time.Time{}
	lyricResult = Lyrics{Status: "Finding synchronized lyrics…"}
	go func() {
		defer cancel()
		l := lookupLyrics(ctx, m)
		lyricMu.Lock()
		defer lyricMu.Unlock()
		if lyricGeneration == g {
			lyricResult = l
			if len(l.Lines) == 0 {
				lyricRetry = time.Now().Add(5 * time.Minute)
			}
		}
	}()
	return lyricResult
}
