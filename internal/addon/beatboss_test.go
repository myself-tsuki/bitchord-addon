package addon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFrontendBeatbossByHostAndHeader(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("melo.example.com")
	s.LastwaveHosts = ParseHosts("lastwave.example.com")
	s.BeatbossHosts = ParseHosts(" BeatBoss.Example.com , www.beatboss.example.com.")

	for _, host := range []string{"beatboss.example.com", "BEATBOSS.example.com:443", "www.beatboss.example.com"} {
		if w := landing(t, s, host, nil); !samePage(w.Body.Bytes(), beatbossHTML) {
			t.Fatalf("%s: want BeatBoss page", host)
		}
	}
	if w := landing(t, s, "127.0.0.1:8787", map[string]string{"X-Forwarded-Host": "beatboss.example.com"}); !samePage(w.Body.Bytes(), beatbossHTML) {
		t.Fatal("X-Forwarded-Host should select BeatBoss")
	}
	for _, v := range []string{"beatboss", " BeatBoss "} {
		if w := landing(t, s, "127.0.0.1:8787", map[string]string{FrontendHeader: v}); !samePage(w.Body.Bytes(), beatbossHTML) {
			t.Fatalf("X-Addon-Frontend: %q should select BeatBoss", v)
		}
	}
}

func TestBeatbossPageBranding(t *testing.T) {
	for _, want := range []string{"<title>BeatBoss", "Add it in BeatBoss", "/manifest.json", "/usage", "#1db954", "assets/images/beatboss-logo.png"} {
		if !bytes.Contains(beatbossHTML, []byte(want)) {
			t.Fatalf("beatboss.html missing %q", want)
		}
	}
	for _, banned := range []string{"BitChord", "Melo", "LastWave"} {
		if bytes.Contains(beatbossHTML, []byte(banned)) {
			t.Fatalf("beatboss.html must not mention %s", banned)
		}
	}
}

func TestBeatbossDomainManifest(t *testing.T) {
	s := New()
	s.BeatbossHosts = ParseHosts("beatboss.example.com")
	req := httptest.NewRequest(http.MethodGet, "https://beatboss.example.com/"+testKey+"/manifest.json", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var m Manifest
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "in.kouzu.muzo-data.beatboss" {
		t.Fatalf("want BeatBoss id, got %s", m.ID)
	}
	if m.ContentType != "music" {
		t.Fatalf("want contentType music, got %q", m.ContentType)
	}
	wantRes := []string{"search", "stream", "catalog", "lyrics", "resolve"}
	if !reflect.DeepEqual(m.Resources, wantRes) {
		t.Fatalf("resources: got %v want %v", m.Resources, wantRes)
	}
	for _, other := range []string{"BitChord", "Melo", "LastWave"} {
		if strings.Contains(m.Description, other) {
			t.Fatalf("BeatBoss manifest must not mention %s", other)
		}
	}
}

func TestBeatbossSearchAndCatalog(t *testing.T) {
	s, f := newTest(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/ytm/home") {
			return resp(200, map[string]any{
				"shelves": []any{
					map[string]any{
						"title": "Featured",
						"items": []any{
							map[string]any{"type": "song", "videoId": "R-hYM3BqTbA", "title": "Self Aware", "artists": []any{"Temper City"}, "duration": 180},
							map[string]any{"type": "album", "id": "MPREb_123", "title": "Night Drive", "year": "2024"},
							map[string]any{"type": "artist", "id": "UCabc123", "name": "Temper City"},
							map[string]any{"type": "playlist", "id": "PL12345", "title": "Chill Mix"},
						},
					},
				},
			}), nil
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/ytm/search") {
			if r.URL.Query().Get("filter") != "all" {
				t.Errorf("expected filter=all, got %q", r.URL.Query().Get("filter"))
			}
			return resp(200, map[string]any{
				"items": []any{
					map[string]any{"type": "song", "videoId": "R-hYM3BqTbA", "title": "Self Aware", "artists": []any{"Temper City"}},
					map[string]any{"type": "album", "id": "MPREb_123", "title": "Night Drive"},
					map[string]any{"type": "artist", "id": "UCabc123", "name": "Temper City"},
					map[string]any{"type": "playlist", "id": "PL12345", "title": "Chill Mix"},
					map[string]any{"type": "podcast", "id": "POD1", "title": "Tech Talk"},
				},
			}), nil
		}
		return resp(404, nil), nil
	})
	s.BeatbossHosts = ParseHosts("beatboss.example.com")

	req := httptest.NewRequest(http.MethodGet, "https://beatboss.example.com/"+testKey+"/search?q=self&limit=10", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("search status: %d", w.Code)
	}
	b := body(t, w)
	if len(b["tracks"].([]any)) != 1 || len(b["albums"].([]any)) != 1 || len(b["artists"].([]any)) != 1 ||
		len(b["playlists"].([]any)) != 1 || len(b["podcasts"].([]any)) != 1 {
		t.Fatalf("unexpected search bundle: %v", b)
	}

	cw := do(t, s, "/"+testKey+"/catalog")
	if cw.Code != 200 {
		t.Fatalf("catalog status: %d", cw.Code)
	}
	cb := body(t, cw)
	if len(cb["tracks"].([]any)) != 1 || len(cb["albums"].([]any)) != 1 {
		t.Fatalf("unexpected catalog: %v", cb)
	}
	// Second catalog call hits cache.
	do(t, s, "/"+testKey+"/catalog")
	if len(f.Calls()) != 2 {
		t.Fatalf("expected 2 upstream calls (1 search, 1 catalog), got %d", len(f.Calls()))
	}
}

func TestAlbumArtistPlaylistEndpoints(t *testing.T) {
	s, _ := newTest(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/ytm/album":
			return resp(200, map[string]any{
				"header": map[string]any{"title": "Greatest Hits", "artist": "Famous Artist", "year": "2020"},
				"tracks": []any{map[string]any{"videoId": "R-hYM3BqTbA", "title": "Song 1", "artists": []any{"Famous Artist"}}},
			}), nil
		case "/api/v1/ytm/artist":
			return resp(200, map[string]any{
				"header": map[string]any{"name": "Famous Artist", "description": "Bio"},
				"songs":  []any{map[string]any{"type": "song", "videoId": "R-hYM3BqTbA", "title": "Song 1"}},
				"albums": []any{map[string]any{"type": "album", "id": "MPREb_1", "title": "LP 1"}},
			}), nil
		case "/api/v1/ytm/playlist":
			return resp(200, map[string]any{
				"header":  map[string]any{"title": "Roadtrip", "description": "Driving songs"},
				"tracks":  []any{map[string]any{"videoId": "R-hYM3BqTbA", "title": "Song 1"}},
				"hasMore": false,
			}), nil
		}
		return resp(404, nil), nil
	})

	alb := body(t, do(t, s, "/"+testKey+"/album/MPREb_1"))
	if alb["title"] != "Greatest Hits" || len(alb["tracks"].([]any)) != 1 {
		t.Fatalf("album: %v", alb)
	}
	art := body(t, do(t, s, "/"+testKey+"/artist/UC123"))
	if art["name"] != "Famous Artist" || len(art["tracks"].([]any)) != 1 || len(art["albums"].([]any)) != 1 {
		t.Fatalf("artist: %v", art)
	}
	pl := body(t, do(t, s, "/"+testKey+"/playlist/PL123"))
	if pl["title"] != "Roadtrip" || len(pl["tracks"].([]any)) != 1 || pl["hasMore"] != false {
		t.Fatalf("playlist: %v", pl)
	}
}

func TestResolveAndResolveISRC(t *testing.T) {
	s, _ := newTest(func(r *http.Request) (*http.Response, error) {
		return resp(200, map[string]any{"items": []any{
			map[string]any{"type": "song", "videoId": "aaaaaaaaaaa", "title": "Short", "artists": []any{"A"}, "duration": 100},
			map[string]any{"type": "song", "videoId": "R-hYM3BqTbA", "title": "Self Aware", "artists": []any{"Temper City"}, "duration": 214},
		}}), nil
	})

	w := do(t, s, "/"+testKey+"/resolve?title=Self%20Aware&artist=Temper%20City&durationMs=214000")
	item := body(t, w)["item"].(map[string]any)
	if item["id"] != "R-hYM3BqTbA" {
		t.Fatalf("expected closest duration match, got %v", item)
	}

	iw := do(t, s, "/"+testKey+"/resolve-isrc?isrc=USUG11904206")
	if iw.Code != 200 || body(t, iw)["id"] == "" {
		t.Fatalf("resolve-isrc: %d %s", iw.Code, iw.Body.String())
	}

	if bad := do(t, s, "/"+testKey+"/resolve-isrc"); bad.Code != 400 {
		t.Fatalf("missing isrc should be 400, got %d", bad.Code)
	}
}

func TestLyricsEndpoint(t *testing.T) {
	s, _ := newTest(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/v1/ytm/search" {
			return resp(200, map[string]any{"items": []any{
				map[string]any{"type": "song", "videoId": "R-hYM3BqTbA", "title": "Self Aware", "artists": []any{"Temper City"}},
			}}), nil
		}
		if r.URL.Path == "/api/v1/lyrics" {
			return resp(200, map[string]any{
				"source": "musixmatch",
				"synced": true,
				"lines": []any{
					map[string]any{"startTimeMs": float64(14200), "words": "Look into the mirror"},
					map[string]any{"startTimeMs": float64(65500), "words": "What do you see"},
				},
			}), nil
		}
		return resp(404, nil), nil
	})

	w := do(t, s, "/"+testKey+"/lyrics?artist=Temper%20City&title=Self%20Aware")
	if w.Code != 200 {
		t.Fatalf("lyrics status: %d %s", w.Code, w.Body.String())
	}
	b := body(t, w)
	want := "[00:14.20] Look into the mirror\n[01:05.50] What do you see"
	if b["lyrics"] != want || b["synced"] != true {
		t.Fatalf("lyrics: got %v want %q", b, want)
	}

	// Direct id lookup works too.
	dw := do(t, s, "/"+testKey+"/lyrics?id=R-hYM3BqTbA")
	if dw.Code != 200 || body(t, dw)["lyrics"] != want {
		t.Fatalf("lyrics by id: %d %s", dw.Code, dw.Body.String())
	}
}
