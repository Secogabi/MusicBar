package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Online fallback is enabled by default; it can be disabled in settings.
var coverMu sync.Mutex
var coverKey, coverData string
var coverGeneration uint64
var coverAttempt time.Time
var coverCache = map[string]string{}
var coverOrder []string
var coverCancel context.CancelFunc
var coverClient = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 5 || !artHost(r.URL.Hostname()) {
		return http.ErrUseLastResponse
	}
	if r.URL.Scheme == "http" {
		r.URL.Scheme = "https"
	}
	if r.URL.Scheme != "https" {
		return http.ErrUseLastResponse
	}
	return nil
}}

func artHost(host string) bool {
	return host == "itunes.apple.com" || host == "musicbrainz.org" || host == "coverartarchive.org" || host == "archive.org" || strings.HasSuffix(host, ".archive.org") || strings.HasSuffix(host, ".mzstatic.com") || strings.HasSuffix(host, ".itunes.apple.com")
}
func migrateCoverPrefs(p Prefs) Prefs {
	if p.CoverDefaultVersion < 1 {
		p.OnlineCover = true
		p.CoverDefaultVersion = 1
	}
	return p
}
func coverMediaKey(m Media) string { return mediaKey(m) + "\x00" + m.Album }
func normalizeTrack(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			r = unicode.ToLower(r)
			for _, pair := range []struct {
				chars  string
				letter rune
			}{{"áàâãäåāăą", 'a'}, {"éèêëēėę", 'e'}, {"íìîïīį", 'i'}, {"óòôõöøō", 'o'}, {"úùûüū", 'u'}, {"çćč", 'c'}, {"ñń", 'n'}, {"ýÿ", 'y'}} {
				if strings.ContainsRune(pair.chars, r) {
					return pair.letter
				}
			}
			return r
		}
		return -1
	}, s)
}

var featureRE = regexp.MustCompile(`(?i)\s+(?:[\[(]\s*)?(?:feat\.?|ft\.?|featuring)\s+.*$`)

var remasterRE = regexp.MustCompile(`(?i)\s*(?:[-–—]\s*|[\[(]\s*)(?:(?:19|20)\d{2}\s+)?remaster(?:ed)?(?:\s+(?:19|20)\d{2})?\s*[\])]?\s*$`)

func baseTitle(s string) string {
	s = remasterRE.ReplaceAllString(s, "")
	return strings.TrimSpace(remasterRE.ReplaceAllString(featureRE.ReplaceAllString(s, ""), ""))
}
func primaryArtist(s string) string {
	s = baseTitle(s)
	for _, sep := range []string{",", ";", " & ", " x ", " X ", " / ", " and ", " e "} {
		if i := strings.Index(s, sep); i >= 0 {
			s = s[:i]
		}
	}
	return strings.TrimSpace(s)
}
func matchScore(m Media, title, artist, album string) int {
	t, c := normalizeTrack(m.Title), normalizeTrack(title)
	if t == "" || c == "" {
		return 0
	}
	score := 0
	if t == c {
		score = 50
	} else if normalizeTrack(baseTitle(m.Title)) == normalizeTrack(baseTitle(title)) {
		score = 40
	} else {
		return 0
	}
	a, b := normalizeTrack(m.Artist), normalizeTrack(artist)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		score += 50
	} else if normalizeTrack(primaryArtist(m.Artist)) == normalizeTrack(primaryArtist(artist)) {
		score += 30
	} else {
		return 0
	}
	if m.Album != "" && normalizeTrack(m.Album) == normalizeTrack(album) {
		score += 25
	}
	return score
}
func getCover(m Media, p Prefs) string {
	if !p.OnlineCover {
		return ""
	}
	coverMu.Lock()
	defer coverMu.Unlock()
	if coverKey == coverMediaKey(m) {
		return coverData
	}
	return ""
}
func requestCover(m Media, p Prefs) {
	coverMu.Lock()
	defer coverMu.Unlock()
	if !p.OnlineCover || m.Title == "" || m.Artist == "" || demo {
		if coverCancel != nil {
			coverCancel()
			coverCancel = nil
		}
		coverGeneration++
		coverKey = ""
		coverData = ""
		return
	}
	k := coverMediaKey(m)
	if coverKey == k && (coverData != "" || coverCancel != nil || time.Since(coverAttempt) < 30*time.Second) {
		return
	}
	if coverCancel != nil {
		coverCancel()
	}
	if data := coverCache[k]; data != "" {
		coverGeneration++
		coverKey, coverData, coverCancel = k, data, nil
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	coverCancel = cancel
	coverKey = k
	coverData = ""
	coverAttempt = time.Now()
	coverGeneration++
	gen := coverGeneration
	go func() {
		defer cancel()
		data := lookupCover(ctx, m)
		coverMu.Lock()
		defer coverMu.Unlock()
		if gen == coverGeneration && k == coverKey {
			coverData = data
			if data != "" {
				if len(coverOrder) >= 16 {
					delete(coverCache, coverOrder[0])
					coverOrder = coverOrder[1:]
				}
				coverCache[k] = data
				coverOrder = append(coverOrder, k)
			}
			coverCancel = nil
		}
	}()
}

// Serialize and pace searches separately for each catalog.
var appleGate, mbGate sync.Mutex
var appleLast, mbLast time.Time

func paced(ctx context.Context, gate *sync.Mutex, last *time.Time, interval time.Duration) bool {
	gate.Lock()
	defer gate.Unlock()
	if d := interval - time.Since(*last); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
	}
	if ctx.Err() != nil {
		return false
	}
	*last = time.Now()
	return true
}
func getOnline(ctx context.Context, address string, limit int64) ([]byte, bool) {
	u, e := url.Parse(address)
	if e != nil || u.Scheme != "https" || !artHost(u.Hostname()) {
		return nil, false
	}
	req, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "MusicBar/0.9.1 (open-source desktop media widget)")
	r, e := coverClient.Do(req)
	if e != nil {
		return nil, false
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, false
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
	return b, e == nil && int64(len(b)) <= limit
}
func imageData(b []byte) string {
	cfg, kind, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return ""
	}
	if kind != "jpeg" && kind != "png" && kind != "gif" {
		return ""
	}
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		return ""
	}
	return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(b)
}
func downloadCover(ctx context.Context, address string) string {
	if u, e := url.Parse(address); e == nil && u.Scheme == "http" && artHost(u.Hostname()) {
		u.Scheme = "https"
		address = u.String()
	}
	b, ok := getOnline(ctx, address, 2<<20)
	if !ok {
		return ""
	}
	return imageData(b)
}

type coverCandidate struct {
	address string
	score   int
}

func bestCover(ctx context.Context, c []coverCandidate, max int) string {
	sort.SliceStable(c, func(i, j int) bool { return c[i].score > c[j].score })
	seen := map[string]bool{}
	for _, v := range c {
		if ctx.Err() != nil || max <= 0 {
			return ""
		}
		if seen[v.address] || v.address == "" {
			continue
		}
		seen[v.address] = true
		max--
		if s := downloadCover(ctx, v.address); s != "" {
			return s
		}
	}
	return ""
}
func appleCover(ctx context.Context, m Media, country, term string) string {
	return appleSearch(ctx, m, country, term, false)
}
func albumScore(m Media, artist, album string) int {
	if normalizeTrack(m.Album) == "" || normalizeTrack(m.Album) != normalizeTrack(album) {
		return 0
	}
	a, b := normalizeTrack(m.Artist), normalizeTrack(artist)
	if a != "" && a == b {
		return 100
	}
	if normalizeTrack(primaryArtist(m.Artist)) != "" && normalizeTrack(primaryArtist(m.Artist)) == normalizeTrack(primaryArtist(artist)) {
		return 75
	}
	return 0
}
func appleSearch(ctx context.Context, m Media, country, term string, albumOnly bool) string {
	if !paced(ctx, &appleGate, &appleLast, 3100*time.Millisecond) {
		return ""
	}
	entity := "song"
	if albumOnly {
		entity = "album"
	}
	q := url.Values{"term": {term}, "entity": {entity}, "limit": {"50"}, "country": {country}, "media": {"music"}}
	b, ok := getOnline(ctx, "https://itunes.apple.com/search?"+q.Encode(), 2<<20)
	if !ok {
		return ""
	}
	var result struct {
		Results []struct{ TrackName, ArtistName, CollectionName, ArtworkUrl100 string }
	}
	if json.Unmarshal(b, &result) != nil {
		return ""
	}
	var c []coverCandidate
	for _, t := range result.Results {
		s := matchScore(m, t.TrackName, t.ArtistName, t.CollectionName)
		if albumOnly {
			s = albumScore(m, t.ArtistName, t.CollectionName)
		}
		if s > 0 {
			c = append(c, coverCandidate{t.ArtworkUrl100, s})
		}
	}
	return bestCover(ctx, c, 2)
}

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func lucenePhrase(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
func musicBrainzCover(ctx context.Context, m Media) string {
	if !paced(ctx, &mbGate, &mbLast, 1100*time.Millisecond) {
		return ""
	}
	query := "recording:" + lucenePhrase(baseTitle(m.Title)) + " AND artist:" + lucenePhrase(primaryArtist(m.Artist))
	q := url.Values{"query": {query}, "fmt": {"json"}, "limit": {"12"}}
	b, ok := getOnline(ctx, "https://musicbrainz.org/ws/2/recording/?"+q.Encode(), 2<<20)
	if !ok {
		return ""
	}
	var result struct {
		Recordings []struct {
			Title        string
			ArtistCredit []struct{ Name, Joinphrase string } `json:"artist-credit"`
			Releases     []struct{ ID, Title, Status string }
		}
	}
	if json.Unmarshal(b, &result) != nil {
		return ""
	}
	var c []coverCandidate
	for _, r := range result.Recordings {
		artist := ""
		for _, a := range r.ArtistCredit {
			artist += a.Name + a.Joinphrase
		}
		for _, rel := range r.Releases {
			if !uuidRE.MatchString(rel.ID) {
				continue
			}
			s := matchScore(m, r.Title, artist, rel.Title)
			if s == 0 {
				continue
			}
			if rel.Status == "Official" {
				s += 3
			}
			c = append(c, coverCandidate{"https://coverartarchive.org/release/" + rel.ID + "/front-250", s})
		}
	}
	return bestCover(ctx, c, 3)
}
func lookupCover(ctx context.Context, m Media) string {
	if s := appleCover(ctx, m, "BR", baseTitle(m.Title)+" "+primaryArtist(m.Artist)); s != "" {
		return s
	}
	if ctx.Err() != nil {
		return ""
	}
	if s := appleCover(ctx, m, "US", m.Title+" "+primaryArtist(m.Artist)); s != "" {
		return s
	}
	if ctx.Err() != nil {
		return ""
	}
	if s := musicBrainzCover(ctx, m); s != "" {
		return s
	}
	if ctx.Err() != nil {
		return ""
	}
	if m.Album != "" && m.Artist != "" {
		term := m.Album + " " + primaryArtist(m.Artist)
		for _, region := range []string{"BR", "US"} {
			if s := appleSearch(ctx, m, region, term, true); s != "" {
				return s
			}
		}
		if s := musicBrainzAlbum(ctx, m); s != "" {
			return s
		}
	}
	if ctx.Err() != nil {
		return ""
	}
	return appleCover(ctx, m, "PT", baseTitle(m.Title)+" "+primaryArtist(m.Artist))
}
func musicBrainzAlbum(ctx context.Context, m Media) string {
	if !paced(ctx, &mbGate, &mbLast, 1100*time.Millisecond) {
		return ""
	}
	query := "release:" + lucenePhrase(m.Album) + " AND artist:" + lucenePhrase(primaryArtist(m.Artist))
	q := url.Values{"query": {query}, "fmt": {"json"}, "limit": {"15"}}
	b, ok := getOnline(ctx, "https://musicbrainz.org/ws/2/release/?"+q.Encode(), 2<<20)
	if !ok {
		return ""
	}
	var result struct {
		Releases []struct {
			ID, Title, Status string
			ArtistCredit      []struct{ Name, Joinphrase string } `json:"artist-credit"`
		}
	}
	if json.Unmarshal(b, &result) != nil {
		return ""
	}
	var c []coverCandidate
	for _, r := range result.Releases {
		if !uuidRE.MatchString(r.ID) {
			continue
		}
		artist := ""
		for _, a := range r.ArtistCredit {
			artist += a.Name + a.Joinphrase
		}
		score := albumScore(m, artist, r.Title)
		if score == 0 {
			continue
		}
		if r.Status == "Official" {
			score += 3
		}
		c = append(c, coverCandidate{"https://coverartarchive.org/release/" + r.ID + "/front-250", score})
	}
	return bestCover(ctx, c, 4)
}
