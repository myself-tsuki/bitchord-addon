// Package addon is the Muzo Data addon for BitChord.
//
// Every listener brings their own Muzo Data API key inside the addon URL:
//
//	https://<your-host>/<muzo_live_...>/manifest.json
//
// so each listener only ever spends their own quota. Nothing is stored.
//
// Routes (GET; HEAD where it makes sense):
//
//	/                               landing page that builds the addon URL
//	/assets/fonts/<name>.woff2      the page's self-hosted display face
//	/health                         liveness check, no key
//	/<key>  /<key>/manifest.json    BitChord manifest
//	/<key>/search?q=&quality=       BitChord search  (Muzo /api/v1/ytm/search, 0.25 credit)
//	/<key>/stream/<videoId>         BitChord stream  (Muzo /api/v1/stream, not counted)
//	/<key>/usage                    the key's Muzo quota (free)
//
// /stream returns the direct CDN URL Muzo Data gives, unchanged. Audio never
// passes through this addon.
package addon

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version is reported by /health and the manifest.
const Version = "1.0.0"

// DefaultAPI is the Muzo Data API base URL.
const DefaultAPI = "https://data.kouzu.in"

const searchLimit = 20

var (
	keyRe      = regexp.MustCompile(`^muzo_[A-Za-z0-9_]{8,200}$`)
	videoIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	httpRe     = regexp.MustCompile(`^https?://`)
	numRe      = regexp.MustCompile(`^\d+(\.\d+)?$`)
	clockRe    = regexp.MustCompile(`^\d+(:\d{1,2}){1,2}$`)
	bitDepthRe = regexp.MustCompile(`(?i)(\d{2})\s*-?\s*bit`)
	artSizeRe  = regexp.MustCompile(`(?i)=w\d+-h\d+(-[a-z0-9-]+)?$`)
)

// OpenCDNNodes are Muzo nodes whose /muzo/cnd/ URLs play without auth (from
// /api/v1/stream's cdnInstances, Nov 2026). Used only when the resolver
// refuses because the listener's daily quota is used up, or can't be reached.
// These are third-party audio hosts the player streams from, not hosting code.
var OpenCDNNodes = []string{
	"https://calm-bread-1e03.muzom4andlossless.workers.dev",
	"https://odd-frog-5512.antig9469.workers.dev",
	"https://solitary-sunset-f70c.beifweuhdinwocejwmecinmc.workers.dev",
	"https://velamhere-img.hf.space",
}

var cndPaths = map[string]string{
	"flac": "/muzo/cnd/flac/lossless/",
	"m4a":  "/muzo/cnd/m4a/stream/",
}

//go:embed web/index.html
var landingHTML []byte

// meloHTML is the same key-entry page branded for the Melo app. Only the page
// at / differs; every addon route behaves identically on both domains.
//
//go:embed web/melo.html
var meloHTML []byte

// lastwaveHTML is the same key-entry page branded for the LastWave app
// (lastwave.app). Every addon route behaves identically on its domain too.
//
//go:embed web/lastwave.html
var lastwaveHTML []byte

// beatbossHTML is the same key-entry page branded for BeatBoss.
//
//go:embed web/beatboss.html
var beatbossHTML []byte

// fontFS holds the self-hosted display face (Archivo, SIL OFL 1.1; see
// web/fonts/OFL.txt) served from /assets/fonts/. Both landing pages are
// embedded single files with no asset pipeline, so the binary serves the
// WOFF2 subsets itself instead of calling out to a font CDN.
//
//go:embed web/fonts/archivo-latin.woff2 web/fonts/archivo-latin-ext.woff2
var fontFS embed.FS

// fontAssets maps the request path suffix to its embedded file.
var fontAssets = map[string]string{
	"archivo-latin.woff2":     "web/fonts/archivo-latin.woff2",
	"archivo-latin-ext.woff2": "web/fonts/archivo-latin-ext.woff2",
}

//go:embed web/images/beatboss-logo.png
var beatbossLogoPNG []byte

// FrontendHeader lets the reverse proxy choose the landing page per domain
// (Nginx: proxy_set_header X-Addon-Frontend melo;).
const FrontendHeader = "X-Addon-Frontend"

// Server handles every addon route. Create it with New.
type Server struct {
	API    string       // Muzo Data base URL
	Client *http.Client // upstream client (tests swap the transport)
	Nodes  []string     // open CDN nodes for the quota fallback
	Now    func() time.Time

	// MeloHosts are hostnames (lowercase, no port) that get the Melo page.
	// New fills it from the comma-separated MELO_HOSTS env var.
	MeloHosts map[string]bool

	// LastwaveHosts are hostnames that get the LastWave page.
	// New fills it from the comma-separated LASTWAVE_HOSTS env var.
	LastwaveHosts map[string]bool

	// BeatbossHosts are hostnames that get the BeatBoss page.
	// New fills it from the comma-separated BEATBOSS_HOSTS env var.
	BeatbossHosts map[string]bool

	cache *ttlCache
	bg    sync.WaitGroup
}

// New returns a Server with production defaults.
func New() *Server {
	return &Server{
		API:           DefaultAPI,
		Client:        &http.Client{Timeout: 15 * time.Second},
		Nodes:         OpenCDNNodes,
		Now:           time.Now,
		MeloHosts:     ParseHosts(os.Getenv("MELO_HOSTS")),
		LastwaveHosts: ParseHosts(os.Getenv("LASTWAVE_HOSTS")),
		BeatbossHosts: ParseHosts(os.Getenv("BEATBOSS_HOSTS")),
		cache:         newTTLCache(500, 10*time.Minute),
	}
}

// serveFont serves one embedded WOFF2 subset. The names are fixed and the
// bytes ship with the binary, so the response is immutable and long-cached.
func (s *Server) serveFont(w http.ResponseWriter, r *http.Request, name string) {
	path, ok := fontAssets[name]
	if !ok {
		writeError(w, 404, "Not found", nil)
		return
	}
	b, err := fontFS.ReadFile(path)
	if err != nil {
		writeError(w, 404, "Not found", nil)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "font/woff2")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	// Fonts are fetched in CORS mode even same-origin, so the page cannot use
	// the face without this header (e.g. when served through a proxy or preview).
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method == http.MethodHead {
		w.WriteHeader(200)
		return
	}
	_, _ = w.Write(b)
}

// ParseHosts turns "melo.example.com, www.melo.example.com" into a set.
func ParseHosts(list string) map[string]bool {
	set := map[string]bool{}
	for _, h := range strings.Split(list, ",") {
		if h = normalizeHost(h); h != "" {
			set[h] = true
		}
	}
	return set
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(h, ".")
}

// Frontend reports which landing page a request gets: "melo", "lastwave",
// "beatboss" or "bitchord".
func (s *Server) Frontend(r *http.Request) string {
	switch strings.ToLower(strings.TrimSpace(r.Header.Get(FrontendHeader))) {
	case "melo":
		return "melo"
	case "lastwave":
		return "lastwave"
	case "beatboss":
		return "beatboss"
	}
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = strings.Split(fh, ",")[0]
	}
	h := normalizeHost(host)
	if s.MeloHosts[h] {
		return "melo"
	}
	if s.LastwaveHosts[h] {
		return "lastwave"
	}
	if s.BeatbossHosts[h] {
		return "beatboss"
	}
	return "bitchord"
}

// Wait blocks until background work (queueing uncatalogued tracks) is done.
func (s *Server) Wait() { s.bg.Wait() }

// ClearCache empties the search cache (tests).
func (s *Server) ClearCache() { s.cache.clear() }

// ---------------------------------------------------------------- manifest

type option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type setting struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"`
	Label   string   `json:"label"`
	Default string   `json:"default"`
	Options []option `json:"options"`
}

// Manifest is the BitChord/BeatBoss addon manifest.
type Manifest struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Version            string    `json:"version"`
	Description        string    `json:"description"`
	ContentType        string    `json:"contentType,omitempty"`
	Types              []string  `json:"types,omitempty"`
	Resources          []string  `json:"resources"`
	AllowDownloads     int       `json:"allowDownloads"`
	CheckValidLossless int       `json:"checkValidLossless"`
	Settings           []setting `json:"settings"`
}

// BuildManifest returns the manifest served at /<key>/manifest.json.
func BuildManifest() Manifest {
	return Manifest{
		ID:                 "in.kouzu.muzo-data.bitchord",
		Name:               "Muzo Data",
		Version:            Version,
		Description:        "Lossless FLAC and AAC from Muzo Data (data.kouzu.in), using your own API key and quota.",
		Resources:          []string{"search", "stream"},
		AllowDownloads:     1,
		CheckValidLossless: 0,
		Settings: []setting{{
			Key: "quality", Type: "select", Label: "Audio quality", Default: "lossless",
			Options: []option{
				{Value: "lossless", Label: "Lossless (FLAC, up to 24-bit)"},
				{Value: "high", Label: "High (AAC 256 kbps)"},
			},
		}},
	}
}

// BuildMeloManifest is the manifest served on the Melo domain, following
// Melo's add-on spec (aarush-io/melo docs/ADDONS.md). Same routes and quality
// picker as BitChord; Lossless stays first because Melo sends the first
// option when the listener has not picked one. No bitchordAuth: Melo refuses it.
func BuildMeloManifest() Manifest {
	m := BuildManifest()
	m.ID = "in.kouzu.muzo-data.melo"
	m.Description = "Lossless FLAC and AAC from Muzo Data (data.kouzu.in) for Melo, using your own API key and quota."
	return m
}

// BuildLastwaveManifest is the manifest served on the LastWave domain. Same
// routes and quality picker; only the id and description differ.
func BuildLastwaveManifest() Manifest {
	m := BuildManifest()
	m.ID = "in.kouzu.muzo-data.lastwave"
	m.Description = "Lossless FLAC and AAC from Muzo Data (data.kouzu.in) for LastWave, using your own API key and quota."
	return m
}

// BuildBeatbossManifest is the manifest served on the BeatBoss domain.
func BuildBeatbossManifest() Manifest {
	m := BuildManifest()
	m.ID = "in.kouzu.muzo-data.beatboss"
	m.Description = "Lossless FLAC and AAC from Muzo Data (data.kouzu.in) for BeatBoss, using your own API key and quota."
	m.ContentType = "music"
	m.Types = []string{"track", "album", "artist", "playlist"}
	m.Resources = []string{"search", "stream", "catalog", "lyrics", "resolve"}
	return m
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, status int, v any, extra map[string]string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*")
	for k, val := range extra {
		h.Set(k, val)
	}
	w.WriteHeader(status)
	_, _ = w.Write(bytes.TrimRight(buf.Bytes(), "\n"))
}

func writeError(w http.ResponseWriter, status int, msg string, extra map[string]string) {
	writeJSON(w, status, map[string]string{"error": msg}, extra)
}

// SecondsUntilUTCMidnight is how long until Muzo quotas reset (00:00 UTC).
func SecondsUntilUTCMidnight(now time.Time) int {
	u := now.UTC()
	next := time.Date(u.Year(), u.Month(), u.Day()+1, 0, 0, 0, 0, time.UTC)
	s := int(math.Ceil(next.Sub(u).Seconds()))
	if s < 1 {
		return 1
	}
	return s
}

// upstreamError maps a Muzo error status to what BitChord expects.
func (s *Server) upstreamError(w http.ResponseWriter, status int, fallback string) {
	switch {
	case status == 401 || status == 403:
		writeError(w, 401, "Muzo Data rejected this API key. Check the key in your addon URL.", nil)
	case status == 429:
		wait := SecondsUntilUTCMidnight(s.Now())
		writeError(w, 429, "Muzo Data daily quota used up; it resets at 00:00 UTC.",
			map[string]string{"Retry-After": strconv.Itoa(wait)})
	case status == 404:
		if fallback == "" {
			fallback = "Not found"
		}
		writeError(w, 404, fallback, nil)
	default:
		writeError(w, 502, fmt.Sprintf("Muzo Data answered %d.", status), nil)
	}
}

// FormatsForQuality turns BitChord's quality value into formats to try.
func FormatsForQuality(q string) []string {
	switch strings.ToLower(q) {
	case "high", "low", "aac", "m4a":
		return []string{"m4a"}
	}
	return []string{"flac", "m4a"} // lossless, max, hires, anything unknown
}

// BitDepthFromQuality: "lossless_24bit" -> 24, anything else -> 0.
func BitDepthFromQuality(q any) int {
	str, _ := q.(string)
	m := bitDepthRe.FindStringSubmatch(str)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// ------------------------------------------------- search result parsing

func pickArray(data any) []any {
	if arr, ok := data.([]any); ok {
		return arr
	}
	obj, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	for _, k := range []string{"items", "results", "tracks", "songs", "contents", "data"} {
		switch v := obj[k].(type) {
		case []any:
			return v
		case map[string]any:
			if inner := pickArray(v); len(inner) > 0 {
				return inner
			}
		}
	}
	return nil
}

// first returns the first present, non-null field (JS `a ?? b ?? c`).
func first(obj map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := obj[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func artistText(item map[string]any) string {
	switch a := first(item, "artists", "artist", "author", "authors").(type) {
	case string:
		return a
	case []any:
		names := []string{}
		for _, x := range a {
			var n string
			if s, ok := x.(string); ok {
				n = s
			} else if m, ok := x.(map[string]any); ok {
				n = str(m["name"])
			}
			if n != "" {
				names = append(names, n)
			}
		}
		return strings.Join(names, ", ")
	case map[string]any:
		return str(a["name"])
	}
	return ""
}

func albumText(item map[string]any) string {
	switch a := item["album"].(type) {
	case string:
		return a
	case map[string]any:
		if n := str(a["name"]); n != "" {
			return n
		}
		return str(a["title"])
	}
	return ""
}

// ParseDuration accepts 214, "214", "3:34" or "1:02:03" and returns seconds.
func ParseDuration(item map[string]any) (float64, bool) {
	switch raw := first(item, "duration", "durationSeconds", "lengthSeconds", "duration_seconds", "length").(type) {
	case float64:
		if math.IsInf(raw, 0) || math.IsNaN(raw) || raw <= 0 {
			return 0, false
		}
		if raw > 36000 {
			return math.Round(raw / 1000), true // tolerate milliseconds
		}
		return raw, true
	case string:
		if numRe.MatchString(raw) {
			f, err := strconv.ParseFloat(raw, 64)
			return f, err == nil && f > 0
		}
		if clockRe.MatchString(raw) {
			total := 0.0
			for _, p := range strings.Split(raw, ":") {
				n, _ := strconv.Atoi(p)
				total = total*60 + float64(n)
			}
			return total, total > 0
		}
	}
	return 0, false
}

func width(v any) float64 {
	if m, ok := v.(map[string]any); ok {
		if w, ok := m["width"].(float64); ok {
			return w
		}
	}
	return 0
}

func artwork(item map[string]any) string {
	list := first(item, "thumbnails", "thumbnail", "artwork")
	if m, ok := list.(map[string]any); ok {
		if inner, ok := m["thumbnails"].([]any); ok {
			list = inner
		}
	}
	var u string
	switch l := list.(type) {
	case string:
		u = l
	case []any:
		if len(l) > 0 {
			sorted := append([]any(nil), l...)
			sort.SliceStable(sorted, func(i, j int) bool { return width(sorted[i]) > width(sorted[j]) })
			switch b := sorted[0].(type) {
			case string:
				u = b
			case map[string]any:
				u = str(b["url"])
			}
		}
	}
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	if !httpRe.MatchString(u) {
		return ""
	}
	// YouTube Music artwork can be requested at a bigger size.
	return artSizeRe.ReplaceAllString(u, "=w544-h544-l90-rj")
}

// Track is one BitChord search row.
type Track struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Artist       string   `json:"artist"`
	Album        string   `json:"album,omitempty"`
	Format       string   `json:"format"`
	AudioQuality string   `json:"audioQuality"`
	Duration     *float64 `json:"duration,omitempty"`
	ArtworkURL   string   `json:"artworkURL,omitempty"`
}

var songTypes = map[string]bool{"song": true, "songs": true, "video": true, "videos": true, "track": true}

// ToTracks turns a Muzo /ytm/search answer into BitChord search rows.
func ToTracks(data any, quality string) []Track {
	lossless := FormatsForQuality(quality)[0] == "flac"
	seen := map[string]bool{}
	tracks := []Track{}
	for _, raw := range pickArray(data) {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ := str(item["type"])
		if typ == "" {
			typ = str(item["resultType"])
		}
		if typ == "" {
			typ = "song"
		}
		if !songTypes[strings.ToLower(typ)] {
			continue
		}
		id := str(item["videoId"])
		if id == "" {
			id = str(item["id"])
		}
		title := str(item["title"])
		if title == "" {
			title = str(item["name"])
		}
		if !videoIDRe.MatchString(id) || title == "" || seen[id] {
			continue
		}
		seen[id] = true
		t := Track{ID: id, Title: title, Artist: artistText(item), Album: albumText(item),
			Format: "aac", AudioQuality: "HIGH"}
		if lossless {
			t.Format, t.AudioQuality = "flac", "LOSSLESS"
		}
		if d, ok := ParseDuration(item); ok {
			t.Duration = &d
		}
		t.ArtworkURL = artwork(item)
		tracks = append(tracks, t)
	}
	return tracks
}

// ------------------------------------------------------------- small cache

type cacheEntry struct {
	value any
	exp   time.Time
}

// ttlCache is a small insertion-ordered cache that saves listeners' quota.
type ttlCache struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration
	items map[string]cacheEntry
	order []string
}

func newTTLCache(max int, ttl time.Duration) *ttlCache {
	return &ttlCache{max: max, ttl: ttl, items: map[string]cacheEntry{}}
}

func (c *ttlCache) get(k string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[k]
	if !ok {
		return nil, false
	}
	if time.Now().After(e.exp) {
		delete(c.items, k)
		return nil, false
	}
	return e.value, true
}

func (c *ttlCache) set(k string, v any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[k]; !exists {
		for len(c.items) >= c.max && len(c.order) > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.items, oldest)
		}
		c.order = append(c.order, k)
	}
	c.items[k] = cacheEntry{value: v, exp: time.Now().Add(c.ttl)}
}

func (c *ttlCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = map[string]cacheEntry{}
	c.order = nil
}

// ---------------------------------------------------------------- upstream

func (s *Server) get(u string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return s.Client.Do(req)
}

func decodeBody(res *http.Response) any {
	defer res.Body.Close()
	var v any
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v); err != nil {
		return nil
	}
	return v
}

func drain(res *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
}

func isOK(res *http.Response) bool {
	return res != nil && res.StatusCode >= 200 && res.StatusCode < 300
}

// directFallback builds the same direct URL the resolver would give from the
// open nodes. A 1-byte request confirms it plays; the URL goes to the player.
func (s *Server) directFallback(format, id string) string {
	for _, node := range s.Nodes {
		u := node + cndPaths[format] + url.PathEscape(id)
		res, err := s.get(u, map[string]string{"Range": "bytes=0-0"})
		if err != nil {
			continue // try the next node
		}
		drain(res)
		if res.StatusCode == 200 || res.StatusCode == 206 {
			return u
		}
		if res.StatusCode == 404 {
			return "" // same catalog on every node
		}
	}
	return ""
}

// firstURL returns the first usable http(s) URL among a field and its list twin.
func firstURL(candidates ...any) string {
	for _, c := range candidates {
		list, ok := c.([]any)
		if !ok {
			list = []any{c}
		}
		for _, u := range list {
			if s, ok := u.(string); ok && httpRe.MatchString(s) {
				return s
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------- routes

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, key string) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	quality := r.URL.Query().Get("quality")
	if q == "" {
		writeJSON(w, 200, map[string]any{"tracks": []Track{}}, nil)
		return
	}
	cacheKey := key + "\n" + strings.ToLower(q)
	data, hit := s.cache.get(cacheKey)
	if !hit {
		runes := []rune(q)
		if len(runes) > 200 {
			runes = runes[:200]
		}
		params := url.Values{}
		params.Set("q", string(runes))
		params.Set("filter", "songs")
		params.Set("limit", strconv.Itoa(searchLimit))
		res, err := s.get(s.API+"/api/v1/ytm/search?"+params.Encode(),
			map[string]string{"X-API-Key": key, "Accept": "application/json"})
		if err != nil {
			writeError(w, 502, "Could not reach Muzo Data.", nil)
			return
		}
		if !isOK(res) {
			drain(res)
			s.upstreamError(w, res.StatusCode, "No results")
			return
		}
		data = decodeBody(res)
		s.cache.set(cacheKey, data)
	}
	writeJSON(w, 200, map[string]any{"tracks": ToTracks(data, quality)}, nil)
}

// handleStream asks Muzo's stream resolver (not counted against the daily
// quota) and hands BitChord the CDN URL it returns, unchanged. The player
// fetches audio straight from the Muzo CDN: this addon never proxies it.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request, key, rawID string) {
	id, err := url.PathUnescape(rawID)
	if err != nil {
		writeError(w, 400, "Bad track id", nil)
		return
	}
	if !videoIDRe.MatchString(id) {
		writeError(w, 404, "Not a Muzo track id", nil)
		return
	}

	res, err := s.get(s.API+"/api/v1/stream?id="+url.QueryEscape(id),
		map[string]string{"X-API-Key": key, "Accept": "application/json"})
	if err != nil {
		res = nil // resolver unreachable: try the direct fallback below
	}
	status := 502
	var data map[string]any
	if res != nil {
		status = res.StatusCode
		if isOK(res) {
			data, _ = decodeBody(res).(map[string]any)
		} else {
			drain(res)
		}
	}
	wantLossless := FormatsForQuality(r.URL.Query().Get("quality"))[0] == "flac"
	var lossless, aac string
	if data != nil {
		lossless = firstURL(data["losslessUrl"], data["losslessUrls"])
		aac = firstURL(data["m4aUrl"], data["m4aUrls"])
	}

	// Quota used up (429) or resolver down: audio streaming stays unlimited,
	// so hand out the same direct URL instead of failing playback.
	if data == nil && (status == 429 || status >= 500) {
		if wantLossless {
			lossless = s.directFallback("flac", id)
		}
		if lossless == "" {
			aac = s.directFallback("m4a", id)
		}
	}

	if wantLossless && lossless != "" {
		out := map[string]any{"url": lossless, "format": "flac", "codec": "flac", "container": "flac",
			"manifest": "none", "encrypted": false, "quality": "Lossless"}
		if data != nil {
			if bd := BitDepthFromQuality(data["quality"]); bd > 0 {
				out["bitDepth"] = bd
				out["quality"] = fmt.Sprintf("Lossless · %d-bit", bd)
			}
		}
		writeJSON(w, 200, out, nil)
		return
	}
	if aac != "" {
		writeJSON(w, 200, map[string]any{"url": aac, "format": "aac", "codec": "aac", "container": "mp4",
			"manifest": "none", "encrypted": false, "quality": "AAC"}, nil)
		return
	}

	fail := status
	if isOK(res) || status == 404 || status == 429 {
		fail = 404
	}
	if fail == 404 {
		// Not in the catalog yet: queue it (free, no key) so it streams next time.
		s.bg.Add(1)
		go func() {
			defer s.bg.Done()
			if res, err := s.get(s.API+"/api/v1/stream/add?id="+url.QueryEscape(id), nil); err == nil {
				drain(res)
			}
		}()
	}
	s.upstreamError(w, fail, "This track is not in the Muzo catalog yet; it has been queued.")
}

func (s *Server) handleUsage(w http.ResponseWriter, key string) {
	res, err := s.get(s.API+"/api/v1/user/usage", map[string]string{"X-API-Key": key})
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if !isOK(res) {
		drain(res)
		s.upstreamError(w, res.StatusCode, "")
		return
	}
	d, _ := decodeBody(res).(map[string]any)
	if d == nil {
		d = map[string]any{}
	}
	// Only quota numbers: never echo account details (name, email) back out.
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"dailyLimit":     first(d, "dailyLimit", "limit"),
		"usedToday":      first(d, "usageToday", "used"),
		"remainingToday": first(d, "remainingToday", "remaining"),
		"tier":           first(d, "validityLabel"),
	}, nil)
}

// ServeHTTP routes every request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Range, Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, 405, "Method not allowed", nil)
		return
	}

	var parts []string
	for _, p := range strings.Split(r.URL.EscapedPath(), "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}

	if len(parts) == 0 {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "public, max-age=300")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Vary", "Host, X-Forwarded-Host, "+FrontendHeader)
		page := landingHTML
		switch s.Frontend(r) {
		case "melo":
			page = meloHTML
		case "lastwave":
			page = lastwaveHTML
		case "beatboss":
			page = beatbossHTML
		}
		h.Set("Vary", "Host, X-Forwarded-Host, X-Forwarded-Proto, "+FrontendHeader)
		_, _ = w.Write(renderPage(page, requestOrigin(r)))
		return
	}
	if len(parts) == 1 && parts[0] == "robots.txt" {
		serveRobots(w, r)
		return
	}
	if len(parts) == 1 && parts[0] == "sitemap.xml" {
		serveSitemap(w, r)
		return
	}
	if len(parts) == 1 && parts[0] == "health" {
		writeJSON(w, 200, map[string]any{"ok": true, "version": Version}, nil)
		return
	}
	if len(parts) == 3 && parts[0] == "assets" && parts[1] == "fonts" {
		s.serveFont(w, r, parts[2])
		return
	}
	if len(parts) == 3 && parts[0] == "assets" && parts[1] == "images" && parts[2] == "beatboss-logo.png" {
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		h.Set("Content-Length", strconv.Itoa(len(beatbossLogoPNG)))
		if r.Method == http.MethodHead {
			w.WriteHeader(200)
			return
		}
		_, _ = w.Write(beatbossLogoPNG)
		return
	}

	key, err := url.PathUnescape(parts[0])
	if err != nil || !keyRe.MatchString(key) {
		writeError(w, 404, "Put your Muzo Data API key in the URL: /<muzo_live_...>/manifest.json", nil)
		return
	}
	rest := parts[1:]
	switch {
	case len(rest) == 0 || (len(rest) == 1 && rest[0] == "manifest.json"):
		m := BuildManifest()
		switch s.Frontend(r) {
		case "melo":
			m = BuildMeloManifest()
		case "lastwave":
			m = BuildLastwaveManifest()
		case "beatboss":
			m = BuildBeatbossManifest()
		}
		writeJSON(w, 200, m, map[string]string{"Cache-Control": "public, max-age=600",
			"Vary": "Host, X-Forwarded-Host, " + FrontendHeader})
	case len(rest) == 1 && rest[0] == "search":
		if s.Frontend(r) == "beatboss" {
			s.handleBeatbossSearch(w, r, key)
		} else {
			s.handleSearch(w, r, key)
		}
	case len(rest) == 1 && rest[0] == "resolve":
		s.handleResolve(w, r, key)
	case len(rest) == 1 && rest[0] == "resolve-isrc":
		s.handleResolveISRC(w, r, key)
	case len(rest) == 1 && rest[0] == "catalog":
		s.handleCatalog(w, r, key)
	case len(rest) == 2 && rest[0] == "album":
		s.handleAlbum(w, r, key, rest[1])
	case len(rest) == 2 && rest[0] == "artist":
		s.handleArtist(w, r, key, rest[1])
	case len(rest) == 2 && rest[0] == "playlist":
		s.handlePlaylist(w, r, key, rest[1])
	case len(rest) == 1 && rest[0] == "lyrics":
		s.handleLyrics(w, r, key)
	case len(rest) == 2 && rest[0] == "stream":
		s.handleStream(w, r, key, rest[1])
	case len(rest) == 1 && rest[0] == "usage":
		s.handleUsage(w, key)
	default:
		writeError(w, 404, "Not found", nil)
	}
}
