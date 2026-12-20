package addon

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// AlbumItem is a BeatBoss album summary object.
type AlbumItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title,omitempty"`
	Artist     string `json:"artist,omitempty"`
	Image      string `json:"image,omitempty"`
	ArtworkURL string `json:"artworkURL,omitempty"`
	Year       string `json:"year,omitempty"`
}

// ArtistItem is a BeatBoss artist summary object.
type ArtistItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Image      string `json:"image,omitempty"`
	ArtworkURL string `json:"artworkURL,omitempty"`
}

// PlaylistItem is a BeatBoss playlist summary object.
type PlaylistItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title,omitempty"`
	Image      string `json:"image,omitempty"`
	ArtworkURL string `json:"artworkURL,omitempty"`
	IsPodcast  bool   `json:"isPodcast,omitempty"`
}

// SearchBundle is the BeatBoss multi-type search/catalog response shape.
type SearchBundle struct {
	Tracks    []Track        `json:"tracks"`
	Albums    []AlbumItem    `json:"albums"`
	Artists   []ArtistItem   `json:"artists"`
	Playlists []PlaylistItem `json:"playlists"`
	Podcasts  []PlaylistItem `json:"podcasts"`
}

var (
	albumTypes    = map[string]bool{"album": true, "albums": true, "single": true, "ep": true}
	artistTypes   = map[string]bool{"artist": true, "artists": true}
	playlistTypes = map[string]bool{"playlist": true, "playlists": true, "community_playlist": true, "featured_playlist": true}
	podcastTypes  = map[string]bool{"podcast": true, "podcasts": true, "show": true}
)

func yearText(item map[string]any) string {
	switch y := first(item, "year", "releaseYear").(type) {
	case string:
		return y
	case float64:
		if y > 0 {
			return strconv.Itoa(int(y))
		}
	}
	return ""
}

func itemID(item map[string]any) string {
	for _, k := range []string{"id", "browseId", "playlistId", "videoId"} {
		if s := str(item[k]); s != "" {
			return s
		}
	}
	return ""
}

func itemTitle(item map[string]any) string {
	for _, k := range []string{"title", "name"} {
		if s := str(item[k]); s != "" {
			return s
		}
	}
	return ""
}

// collectItems flattens Muzo /ytm/search or shelf-based /ytm/home responses
// into raw item maps.
func collectItems(data any) []map[string]any {
	var out []map[string]any
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, el := range x {
				walk(el)
			}
		case map[string]any:
			if hasAny(x, "contents", "items", "results", "shelves", "sections", "tracks", "songs", "albums", "singles", "videos", "playlists", "artists") &&
				!hasAny(x, "videoId", "browseId", "playlistId") {
				for _, k := range []string{"items", "results", "contents", "shelves", "sections", "tracks", "songs", "albums", "singles", "videos", "playlists", "artists"} {
					if sub, ok := x[k]; ok {
						walk(sub)
					}
				}
				return
			}
			if itemID(x) != "" && itemTitle(x) != "" {
				out = append(out, x)
			}
		}
	}
	walk(data)
	return out
}

func hasAny(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// ToSearchBundle converts a Muzo /ytm/search or /ytm/home payload into a
// BeatBoss SearchBundle.
func ToSearchBundle(data any, quality string) SearchBundle {
	lossless := FormatsForQuality(quality)[0] == "flac"
	b := SearchBundle{
		Tracks:    []Track{},
		Albums:    []AlbumItem{},
		Artists:   []ArtistItem{},
		Playlists: []PlaylistItem{},
		Podcasts:  []PlaylistItem{},
	}
	seenTrack := map[string]bool{}
	seenAlbum := map[string]bool{}
	seenArtist := map[string]bool{}
	seenPlaylist := map[string]bool{}

	for _, item := range collectItems(data) {
		typ := strings.ToLower(str(first(item, "type", "resultType")))
		id := itemID(item)
		title := itemTitle(item)
		if id == "" || title == "" {
			continue
		}
		img := artwork(item)

		switch {
		case typ == "" && videoIDRe.MatchString(id), songTypes[typ]:
			if !videoIDRe.MatchString(id) || seenTrack[id] {
				continue
			}
			seenTrack[id] = true
			t := Track{
				ID:           id,
				Title:        title,
				Artist:       artistText(item),
				Album:        albumText(item),
				Format:       "aac",
				AudioQuality: "HIGH",
				ArtworkURL:   img,
			}
			if lossless {
				t.Format, t.AudioQuality = "flac", "LOSSLESS"
			}
			if d, ok := ParseDuration(item); ok {
				t.Duration = &d
			}
			b.Tracks = append(b.Tracks, t)

		case albumTypes[typ] || (typ == "" && strings.HasPrefix(id, "MPREb_")):
			if seenAlbum[id] {
				continue
			}
			seenAlbum[id] = true
			b.Albums = append(b.Albums, AlbumItem{
				ID:         id,
				Name:       title,
				Title:      title,
				Artist:     artistText(item),
				Image:      img,
				ArtworkURL: img,
				Year:       yearText(item),
			})

		case artistTypes[typ] || (typ == "" && strings.HasPrefix(id, "UC")):
			if seenArtist[id] {
				continue
			}
			seenArtist[id] = true
			b.Artists = append(b.Artists, ArtistItem{
				ID:         id,
				Name:       title,
				Image:      img,
				ArtworkURL: img,
			})

		case podcastTypes[typ]:
			if seenPlaylist[id] {
				continue
			}
			seenPlaylist[id] = true
			b.Podcasts = append(b.Podcasts, PlaylistItem{
				ID:         id,
				Name:       title,
				Title:      title,
				Image:      img,
				ArtworkURL: img,
				IsPodcast:  true,
			})

		case playlistTypes[typ] || (typ == "" && (strings.HasPrefix(id, "PL") || strings.HasPrefix(id, "VL") || strings.HasPrefix(id, "OLAK") || strings.HasPrefix(id, "RD"))):
			if seenPlaylist[id] {
				continue
			}
			seenPlaylist[id] = true
			b.Playlists = append(b.Playlists, PlaylistItem{
				ID:         id,
				Name:       title,
				Title:      title,
				Image:      img,
				ArtworkURL: img,
			})
		}
	}
	return b
}

// formatLRC turns Muzo /api/v1/lyrics JSON into an LRC string (or plain text).
func formatLRC(data map[string]any) (string, bool) {
	if raw := str(data["lrc"]); raw != "" {
		return raw, true
	}
	if lines, ok := data["lines"].([]any); ok && len(lines) > 0 {
		var sb strings.Builder
		synced := false
		for _, el := range lines {
			m, ok := el.(map[string]any)
			if !ok {
				continue
			}
			text := str(first(m, "words", "text", "line"))
			if ms, ok := m["startTimeMs"].(float64); ok && ms >= 0 {
				synced = true
				totalCs := int64(math.Round(ms / 10))
				min := totalCs / 6000
				sec := (totalCs % 6000) / 100
				cs := totalCs % 100
				fmt.Fprintf(&sb, "[%02d:%02d.%02d] %s\n", min, sec, cs, text)
			} else if text != "" {
				sb.WriteString(text)
				sb.WriteByte('\n')
			}
		}
		if out := strings.TrimRight(sb.String(), "\n"); out != "" {
			return out, synced
		}
	}
	for _, k := range []string{"plain", "lyrics", "text"} {
		if raw := str(data[k]); raw != "" {
			return raw, false
		}
	}
	return "", false
}

// fetchCachedJSON GETs a Muzo endpoint with X-API-Key and caches successful responses.
func (s *Server) fetchCachedJSON(cacheKey, endpoint, apiKey string) (any, int, error) {
	if v, ok := s.cache.get(cacheKey); ok {
		return v, 200, nil
	}
	res, err := s.get(endpoint, map[string]string{"X-API-Key": apiKey, "Accept": "application/json"})
	if err != nil {
		return nil, 502, err
	}
	if !isOK(res) {
		drain(res)
		return nil, res.StatusCode, nil
	}
	data := decodeBody(res)
	s.cache.set(cacheKey, data)
	return data, 200, nil
}

// parseLimit clamps an optional limit query param into [1, max], defaulting to def.
func parseLimit(raw string, def, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

func (s *Server) handleBeatbossSearch(w http.ResponseWriter, r *http.Request, key string) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	quality := r.URL.Query().Get("quality")
	if q == "" {
		writeJSON(w, 200, SearchBundle{
			Tracks: []Track{}, Albums: []AlbumItem{}, Artists: []ArtistItem{},
			Playlists: []PlaylistItem{}, Podcasts: []PlaylistItem{},
		}, nil)
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), searchLimit, 50)
	runes := []rune(q)
	if len(runes) > 200 {
		runes = runes[:200]
	}
	params := url.Values{}
	params.Set("q", string(runes))
	params.Set("filter", "all")
	params.Set("limit", strconv.Itoa(limit))
	cacheKey := "bbsearch\n" + key + "\n" + strconv.Itoa(limit) + "\n" + strings.ToLower(q)
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/search?"+params.Encode(), key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "No results")
		return
	}
	writeJSON(w, 200, ToSearchBundle(data, quality), nil)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request, key string) {
	quality := r.URL.Query().Get("quality")
	cacheKey := "catalog\n" + key
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/home", key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Catalog unavailable")
		return
	}
	writeJSON(w, 200, ToSearchBundle(data, quality), nil)
}

func (s *Server) handleAlbum(w http.ResponseWriter, r *http.Request, key, rawID string) {
	id, err := url.PathUnescape(rawID)
	if err != nil || id == "" {
		writeError(w, 400, "Bad album id", nil)
		return
	}
	quality := r.URL.Query().Get("quality")
	cacheKey := "album\n" + key + "\n" + id
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/album?id="+url.QueryEscape(id), key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Album not found")
		return
	}
	obj, _ := data.(map[string]any)
	header := obj
	if h, ok := obj["header"].(map[string]any); ok {
		header = h
	}
	img := artwork(header)
	if img == "" {
		img = artwork(obj)
	}
	title := itemTitle(header)
	if title == "" {
		title = itemTitle(obj)
	}
	artist := artistText(header)
	if artist == "" {
		artist = artistText(obj)
	}
	tracks := ToTracks(obj["tracks"], quality)
	if len(tracks) == 0 {
		tracks = ToTracks(obj, quality)
	}
	out := map[string]any{
		"id":         id,
		"title":      title,
		"name":       title,
		"artist":     artist,
		"artworkURL": img,
		"image":      img,
		"tracks":     tracks,
	}
	if y := yearText(header); y != "" {
		out["year"] = y
	}
	writeJSON(w, 200, out, nil)
}

func (s *Server) handleArtist(w http.ResponseWriter, r *http.Request, key, rawID string) {
	id, err := url.PathUnescape(rawID)
	if err != nil || id == "" {
		writeError(w, 400, "Bad artist id", nil)
		return
	}
	quality := r.URL.Query().Get("quality")
	cacheKey := "artist\n" + key + "\n" + id
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/artist?id="+url.QueryEscape(id), key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Artist not found")
		return
	}
	obj, _ := data.(map[string]any)
	header := obj
	if h, ok := obj["header"].(map[string]any); ok {
		header = h
	}
	img := artwork(header)
	if img == "" {
		img = artwork(obj)
	}
	name := itemTitle(header)
	if name == "" {
		name = itemTitle(obj)
	}
	bundle := ToSearchBundle(obj, quality)
	if len(bundle.Tracks) == 0 && obj["songs"] != nil {
		bundle.Tracks = ToTracks(obj["songs"], quality)
	}
	out := map[string]any{
		"id":          id,
		"name":        name,
		"image":       img,
		"artworkURL":  img,
		"description": str(first(header, "description", "bio")),
		"tracks":      bundle.Tracks,
		"albums":      bundle.Albums,
		"playlists":   bundle.Playlists,
	}
	writeJSON(w, 200, out, nil)
}

func (s *Server) handlePlaylist(w http.ResponseWriter, r *http.Request, key, rawID string) {
	id, err := url.PathUnescape(rawID)
	if err != nil || id == "" {
		writeError(w, 400, "Bad playlist id", nil)
		return
	}
	quality := r.URL.Query().Get("quality")
	params := url.Values{}
	params.Set("id", id)
	limitKey := ""
	if l := strings.TrimSpace(r.URL.Query().Get("limit")); l != "" {
		limit := parseLimit(l, 50, 200)
		params.Set("limit", strconv.Itoa(limit))
		limitKey = strconv.Itoa(limit)
	}
	cacheKey := "playlist\n" + key + "\n" + id + "\n" + limitKey
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/playlist?"+params.Encode(), key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Playlist not found")
		return
	}
	obj, _ := data.(map[string]any)
	header := obj
	if h, ok := obj["header"].(map[string]any); ok {
		header = h
	}
	img := artwork(header)
	if img == "" {
		img = artwork(obj)
	}
	title := itemTitle(header)
	if title == "" {
		title = itemTitle(obj)
	}
	tracks := ToTracks(obj["tracks"], quality)
	if len(tracks) == 0 {
		tracks = ToTracks(obj, quality)
	}
	out := map[string]any{
		"id":          id,
		"title":       title,
		"name":        title,
		"description": str(first(header, "description")),
		"artworkURL":  img,
		"image":       img,
		"tracks":      tracks,
	}
	if hm, ok := obj["hasMore"].(bool); ok {
		out["hasMore"] = hm
	}
	writeJSON(w, 200, out, nil)
}

func (s *Server) resolveFirstTrack(key, query, quality string, durationMs float64) (*Track, int, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("filter", "songs")
	params.Set("limit", "5")
	cacheKey := "resolve\n" + key + "\n" + strings.ToLower(query)
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/ytm/search?"+params.Encode(), key)
	if err != nil || status != 200 {
		return nil, status, err
	}
	tracks := ToTracks(data, quality)
	if len(tracks) == 0 {
		return nil, 200, nil
	}
	best := tracks[0]
	if durationMs > 0 {
		targetSec := durationMs / 1000
		bestDiff := math.Inf(1)
		for _, t := range tracks {
			if t.Duration == nil {
				continue
			}
			diff := math.Abs(*t.Duration - targetSec)
			if diff < bestDiff {
				bestDiff = diff
				best = t
			}
		}
	}
	return &best, 200, nil
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request, key string) {
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	artist := strings.TrimSpace(q.Get("artist"))
	isrc := strings.TrimSpace(q.Get("isrc"))
	quality := q.Get("quality")
	query := strings.TrimSpace(title + " " + artist)
	if query == "" {
		query = isrc
	}
	if query == "" {
		writeError(w, 400, "Provide title, artist, or isrc.", nil)
		return
	}
	var durMs float64
	if raw := strings.TrimSpace(q.Get("durationMs")); raw != "" {
		durMs, _ = strconv.ParseFloat(raw, 64)
	}
	best, status, err := s.resolveFirstTrack(key, query, quality, durMs)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Could not resolve track")
		return
	}
	if best == nil {
		writeJSON(w, 200, map[string]any{"item": nil}, nil)
		return
	}
	writeJSON(w, 200, map[string]any{"item": best}, nil)
}

func (s *Server) handleResolveISRC(w http.ResponseWriter, r *http.Request, key string) {
	isrc := strings.TrimSpace(r.URL.Query().Get("isrc"))
	if isrc == "" {
		writeError(w, 400, "Missing isrc parameter.", nil)
		return
	}
	best, status, err := s.resolveFirstTrack(key, isrc, r.URL.Query().Get("quality"), 0)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Could not resolve ISRC")
		return
	}
	if best == nil {
		writeError(w, 404, "No track found for ISRC", nil)
		return
	}
	writeJSON(w, 200, best, nil)
}

func (s *Server) handleLyrics(w http.ResponseWriter, r *http.Request, key string) {
	q := r.URL.Query()
	id := strings.TrimSpace(q.Get("id"))
	title := strings.TrimSpace(q.Get("title"))
	artist := strings.TrimSpace(q.Get("artist"))
	duration := strings.TrimSpace(q.Get("duration"))

	if !videoIDRe.MatchString(id) {
		query := strings.TrimSpace(title + " " + artist)
		if query == "" {
			writeError(w, 400, "Provide id, or artist and title.", nil)
			return
		}
		best, status, err := s.resolveFirstTrack(key, query, "lossless", 0)
		if err != nil {
			writeError(w, 502, "Could not reach Muzo Data.", nil)
			return
		}
		if status != 200 {
			s.upstreamError(w, status, "Lyrics not found")
			return
		}
		if best == nil {
			writeError(w, 404, "Lyrics not found", nil)
			return
		}
		id = best.ID
		if title == "" {
			title = best.Title
		}
		if artist == "" {
			artist = best.Artist
		}
	}

	params := url.Values{}
	params.Set("id", id)
	if title != "" {
		params.Set("name", title)
	}
	if artist != "" {
		params.Set("artist", artist)
	}
	if duration != "" {
		params.Set("duration", duration)
	}
	cacheKey := "lyrics\n" + key + "\n" + id
	data, status, err := s.fetchCachedJSON(cacheKey, s.API+"/api/v1/lyrics?"+params.Encode(), key)
	if err != nil {
		writeError(w, 502, "Could not reach Muzo Data.", nil)
		return
	}
	if status != 200 {
		s.upstreamError(w, status, "Lyrics not found")
		return
	}
	obj, _ := data.(map[string]any)
	lrc, synced := formatLRC(obj)
	if lrc == "" {
		writeError(w, 404, "Lyrics not found", nil)
		return
	}
	out := map[string]any{
		"id":     id,
		"lyrics": lrc,
		"synced": synced,
	}
	if src := str(obj["source"]); src != "" {
		out["source"] = src
	}
	if lines, ok := obj["lines"]; ok {
		out["lines"] = lines
	}
	writeJSON(w, 200, out, nil)
}
