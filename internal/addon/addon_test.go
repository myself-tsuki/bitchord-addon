package addon

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fake key for tests only (not a real Muzo key).
var testKey = "muzo_live_" + strings.Repeat("ab", 24)

type call struct {
	URL    string
	Header http.Header
}

// fakeRT is a fake upstream: records every call and answers from router.
type fakeRT struct {
	mu     sync.Mutex
	calls  []call
	router func(r *http.Request) (*http.Response, error)
}

func (f *fakeRT) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.calls = append(f.calls, call{URL: r.URL.String(), Header: r.Header.Clone()})
	f.mu.Unlock()
	return f.router(r)
}

func (f *fakeRT) Calls() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func resp(status int, body any) *http.Response {
	var s string
	switch b := body.(type) {
	case string:
		s = b
	case nil:
		s = ""
	default:
		j, _ := json.Marshal(b)
		s = string(j)
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(s))}
}

func newTest(router func(r *http.Request) (*http.Response, error)) (*Server, *fakeRT) {
	f := &fakeRT{router: router}
	s := New()
	s.Client = &http.Client{Transport: f}
	return s, f
}

func do(t *testing.T, s *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "https://addon.example.com"+path, nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	s.Wait()
	return w
}

func body(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("bad JSON %q: %v", w.Body.String(), err)
	}
	return m
}

func fail500(*http.Request) (*http.Response, error) { return resp(500, "nope"), nil }

func TestLandingAndHealthNeedNoKey(t *testing.T) {
	s, f := newTest(fail500)
	home := do(t, s, "/")
	if home.Code != 200 || !strings.Contains(home.Body.String(), "Muzo Data addon") {
		t.Fatalf("landing: %d", home.Code)
	}
	h := body(t, do(t, s, "/health"))
	if !reflect.DeepEqual(h, map[string]any{"ok": true, "version": "1.0.0"}) {
		t.Fatalf("health: %v", h)
	}
	if n := len(f.Calls()); n != 0 {
		t.Fatalf("upstream calls: %d", n)
	}
}

func TestManifestUnderKeyPrefix(t *testing.T) {
	s, f := newTest(fail500)
	for _, p := range []string{"/" + testKey + "/manifest.json", "/" + testKey, "/" + testKey + "/"} {
		w := do(t, s, p)
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		m := body(t, w)
		if m["id"] != "in.kouzu.muzo-data.bitchord" {
			t.Fatalf("id: %v", m["id"])
		}
		if !reflect.DeepEqual(m["resources"], []any{"search", "stream"}) {
			t.Fatalf("resources: %v", m["resources"])
		}
		set := m["settings"].([]any)[0].(map[string]any)
		if set["key"] != "quality" || set["options"].([]any)[0].(map[string]any)["value"] != "lossless" {
			t.Fatalf("settings: %v", set)
		}
		if _, ok := m["bitchordAuth"]; ok {
			t.Fatal("bitchordAuth must not be set")
		}
	}
	if len(f.Calls()) != 0 {
		t.Fatal("manifest must not spend quota")
	}
}

func TestInvalidKeyIs404WithHint(t *testing.T) {
	s, _ := newTest(fail500)
	w := do(t, s, "/notakey/manifest.json")
	if w.Code != 404 || !strings.Contains(body(t, w)["error"].(string), "API key") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestSearchMapsRowsAndCaches(t *testing.T) {
	s, f := newTest(func(r *http.Request) (*http.Response, error) {
		if !strings.HasPrefix(r.URL.String(), "https://data.kouzu.in/api/v1/ytm/search?") {
			t.Errorf("unexpected url %s", r.URL)
		}
		return resp(200, map[string]any{"items": []any{
			map[string]any{
				"type": "song", "videoId": "R-hYM3BqTbA", "title": "Self Aware",
				"artists":  []any{map[string]any{"name": "Temper City", "id": "UC1"}},
				"album":    map[string]any{"name": "Self Aware - Single"},
				"duration": "3:34",
				"thumbnails": []any{
					map[string]any{"url": "https://lh3.googleusercontent.com/x=w60-h60-l90-rj", "width": 60},
					map[string]any{"url": "https://lh3.googleusercontent.com/x=w120-h120-l90-rj", "width": 120},
				},
			},
			map[string]any{"type": "artist", "id": "UCxxxxxxxxxxxxxxxx", "title": "Someone"},
			map[string]any{"type": "song", "videoId": "bad", "title": "Invalid id"},
		}}), nil
	})
	w := do(t, s, "/"+testKey+"/search?q=self%20aware&quality=lossless")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	tracks := body(t, w)["tracks"].([]any)
	if len(tracks) != 1 {
		t.Fatalf("tracks: %v", tracks)
	}
	want := map[string]any{
		"id": "R-hYM3BqTbA", "title": "Self Aware", "artist": "Temper City", "album": "Self Aware - Single",
		"format": "flac", "audioQuality": "LOSSLESS", "duration": float64(214),
		"artworkURL": "https://lh3.googleusercontent.com/x=w544-h544-l90-rj",
	}
	if !reflect.DeepEqual(tracks[0], want) {
		t.Fatalf("row:\n got %v\nwant %v", tracks[0], want)
	}
	sent := f.Calls()[0]
	if sent.Header.Get("X-API-Key") != testKey {
		t.Fatal("key header not sent")
	}
	u, _ := url.Parse(sent.URL)
	if u.Query().Get("q") != "self aware" || u.Query().Get("filter") != "songs" {
		t.Fatalf("query: %v", u.Query())
	}
	// Same query again (other case) is served from cache: no second spend.
	do(t, s, "/"+testKey+"/search?q=Self%20Aware&quality=high")
	if n := len(f.Calls()); n != 1 {
		t.Fatalf("calls after cache hit: %d", n)
	}
}

func TestEmptySearchSpendsNothing(t *testing.T) {
	s, f := newTest(fail500)
	w := do(t, s, "/"+testKey+"/search?q=")
	if w.Body.String() != `{"tracks":[]}` || len(f.Calls()) != 0 {
		t.Fatalf("got %s, %d calls", w.Body.String(), len(f.Calls()))
	}
}

func TestSearchMaps401And429(t *testing.T) {
	s, _ := newTest(func(*http.Request) (*http.Response, error) { return resp(401, map[string]any{"error": "x"}), nil })
	if w := do(t, s, "/"+testKey+"/search?q=a"); w.Code != 401 {
		t.Fatalf("401 -> %d", w.Code)
	}
	s, _ = newTest(func(*http.Request) (*http.Response, error) { return resp(429, map[string]any{"error": "x"}), nil })
	w := do(t, s, "/"+testKey+"/search?q=b")
	if w.Code != 429 {
		t.Fatalf("429 -> %d", w.Code)
	}
	if n, _ := strconv.Atoi(w.Header().Get("Retry-After")); n <= 0 {
		t.Fatal("missing Retry-After")
	}
}

const (
	cdnA = "https://calm-bread-1e03.muzom4andlossless.workers.dev"
	cdnB = "https://odd-frog-5512.antig9469.workers.dev"
)

// streamAnswer is the shape of a real GET /api/v1/stream?id= answer (Nov 2026).
func streamAnswer(id string, extra map[string]any) map[string]any {
	m := map[string]any{
		"id": id, "name": "Self Aware", "artist": "Temper City",
		"cdnBaseUrl": cdnA, "cdnInstances": []any{cdnA, cdnB}, "format": "flac", "quality": "lossless_24bit",
		"losslessUrl":  cdnA + "/muzo/cnd/flac/lossless/" + id,
		"losslessUrls": []any{cdnA + "/muzo/cnd/flac/lossless/" + id, cdnB + "/muzo/cnd/flac/lossless/" + id},
		"m4aUrl":       cdnA + "/muzo/cnd/m4a/stream/" + id,
		"m4aUrls":      []any{cdnA + "/muzo/cnd/m4a/stream/" + id, cdnB + "/muzo/cnd/m4a/stream/" + id},
	}
	for k, v := range extra {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	return m
}

func answerWith(a map[string]any) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) { return resp(200, a), nil }
}

func TestStreamReturnsDirectLosslessURL(t *testing.T) {
	a := streamAnswer("R-hYM3BqTbA", nil)
	s, f := newTest(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://data.kouzu.in/api/v1/stream?id=R-hYM3BqTbA" {
			t.Errorf("url %s", r.URL)
		}
		if r.Header.Get("X-API-Key") != testKey {
			t.Error("key header not sent")
		}
		return resp(200, a), nil
	})
	w := do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA?quality=lossless")
	b := body(t, w)
	if w.Code != 200 || b["url"] != a["losslessUrl"] {
		t.Fatalf("%d %v", w.Code, b)
	}
	if strings.HasPrefix(b["url"].(string), "https://addon.example.com") {
		t.Fatal("must not point back at the addon")
	}
	for k, v := range map[string]any{"codec": "flac", "container": "flac", "manifest": "none", "encrypted": false,
		"bitDepth": float64(24), "quality": "Lossless · 24-bit"} {
		if b[k] != v {
			t.Fatalf("%s = %v, want %v", k, b[k], v)
		}
	}
	if len(f.Calls()) != 1 {
		t.Fatal("one resolver call, no CDN probing")
	}
}

func TestStreamHighAndFlacMissing(t *testing.T) {
	a := streamAnswer("R-hYM3BqTbA", nil)
	s, _ := newTest(answerWith(a))
	high := body(t, do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA?quality=HIGH"))
	if high["url"] != a["m4aUrl"] || high["codec"] != "aac" || high["container"] != "mp4" {
		t.Fatalf("high: %v", high)
	}
	noFlac := streamAnswer("R-hYM3BqTbA", map[string]any{"losslessUrl": nil, "losslessUrls": []any{}})
	s, _ = newTest(answerWith(noFlac))
	b := body(t, do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA?quality=lossless"))
	if b["url"] != noFlac["m4aUrl"] || b["codec"] != "aac" {
		t.Fatalf("no flac: %v", b)
	}
}

func TestStreamUsesListWhenFieldAbsent(t *testing.T) {
	a := streamAnswer("R-hYM3BqTbA", map[string]any{"losslessUrl": nil})
	s, _ := newTest(answerWith(a))
	b := body(t, do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA"))
	if b["url"] != a["losslessUrls"].([]any)[0] {
		t.Fatalf("%v", b)
	}
}

func TestStreamUncataloguedQueues(t *testing.T) {
	s, f := newTest(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.String(), "/api/v1/stream/add") {
			return resp(200, map[string]any{"queued": []any{"dQw4w9WgXcQ"}}), nil
		}
		return resp(404, map[string]any{"error": "not found"}), nil
	})
	if w := do(t, s, "/"+testKey+"/stream/dQw4w9WgXcQ"); w.Code != 404 {
		t.Fatalf("status %d", w.Code)
	}
	var add *call
	for _, c := range f.Calls() {
		if strings.Contains(c.URL, "/api/v1/stream/add") {
			c := c
			add = &c
		}
	}
	if add == nil {
		t.Fatal("not queued")
	}
	if add.Header.Get("X-API-Key") != "" {
		t.Fatal("stream/add needs no key")
	}
}

func TestStreamMaps401AndNetworkErrors(t *testing.T) {
	s, _ := newTest(func(*http.Request) (*http.Response, error) { return resp(401, map[string]any{}), nil })
	if w := do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA"); w.Code != 401 {
		t.Fatalf("401 -> %d", w.Code)
	}
	s, _ = newTest(func(*http.Request) (*http.Response, error) { return nil, errors.New("network down") })
	if w := do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA"); w.Code != 502 {
		t.Fatalf("network -> %d", w.Code)
	}
}

func TestStreamRejectsBadIDsAndNoMediaRoute(t *testing.T) {
	s, f := newTest(fail500)
	if w := do(t, s, "/"+testKey+"/stream/abc"); w.Code != 404 {
		t.Fatalf("bad id -> %d", w.Code)
	}
	if w := do(t, s, "/m/sometoken.flac"); w.Code != 404 {
		t.Fatalf("/m -> %d", w.Code)
	}
	if len(f.Calls()) != 0 {
		t.Fatal("no upstream expected")
	}
	s, _ = newTest(answerWith(streamAnswer("R-hYM3BqTbA", nil)))
	if w := do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA"); w.Code != 200 {
		t.Fatalf("ok -> %d", w.Code)
	}
}

func TestUsageReturnsQuotaOnly(t *testing.T) {
	s, _ := newTest(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://data.kouzu.in/api/v1/user/usage" || r.Header.Get("X-API-Key") != testKey {
			t.Errorf("bad usage call %s", r.URL)
		}
		return resp(200, map[string]any{"usageToday": 3, "dailyLimit": 200, "remainingToday": 197,
			"validityLabel": "Free", "user": map[string]any{"email": "a@b.c"}}), nil
	})
	b := body(t, do(t, s, "/"+testKey+"/usage"))
	want := map[string]any{"ok": true, "dailyLimit": float64(200), "usedToday": float64(3),
		"remainingToday": float64(197), "tier": "Free"}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("got %v", b)
	}
}

func TestHelpers(t *testing.T) {
	dur := func(v any, key string) float64 {
		d, _ := ParseDuration(map[string]any{key: v})
		return d
	}
	if dur(float64(214), "duration") != 214 || dur("1:02:03", "duration") != 3723 ||
		dur("180", "durationSeconds") != 180 || dur(float64(214000), "duration") != 214 {
		t.Fatal("ParseDuration")
	}
	if _, ok := ParseDuration(map[string]any{}); ok {
		t.Fatal("empty duration")
	}
	if BitDepthFromQuality("lossless_24bit") != 24 || BitDepthFromQuality("lossless_16bit") != 16 || BitDepthFromQuality("lossless") != 0 {
		t.Fatal("BitDepthFromQuality")
	}
	if !reflect.DeepEqual(FormatsForQuality("LOSSLESS"), []string{"flac", "m4a"}) || !reflect.DeepEqual(FormatsForQuality("low"), []string{"m4a"}) {
		t.Fatal("FormatsForQuality")
	}
	if got := SecondsUntilUTCMidnight(time.Date(2025, 1, 1, 23, 59, 0, 0, time.UTC)); got != 60 {
		t.Fatalf("SecondsUntilUTCMidnight = %d", got)
	}
	rows := ToTracks(map[string]any{"results": []any{map[string]any{"resultType": "song", "videoId": "R-hYM3BqTbA",
		"title": "T", "artists": []any{"A", "B"}}}}, "high")
	if len(rows) != 1 || rows[0].Artist != "A, B" {
		t.Fatalf("ToTracks: %v", rows)
	}
}

func TestQuotaUsedUpFallsBackToOpenNode(t *testing.T) {
	s, _ := newTest(func(r *http.Request) (*http.Response, error) {
		u := r.URL.String()
		if strings.HasPrefix(u, "https://data.kouzu.in/api/v1/stream?") {
			return resp(429, map[string]any{"error": "quota"}), nil
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-API-Key") != "" {
			t.Error("direct URLs need no auth")
		}
		if r.Header.Get("Range") != "bytes=0-0" {
			t.Error("only a 1-byte check")
		}
		if strings.HasPrefix(u, OpenCDNNodes[0]) {
			return nil, errors.New("node down")
		}
		return resp(206, "x"), nil
	})
	b := body(t, do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA?quality=lossless"))
	if b["url"] != OpenCDNNodes[1]+"/muzo/cnd/flac/lossless/R-hYM3BqTbA" || b["codec"] != "flac" {
		t.Fatalf("lossless: %v", b)
	}
	high := body(t, do(t, s, "/"+testKey+"/stream/R-hYM3BqTbA?quality=high"))
	if high["url"] != OpenCDNNodes[1]+"/muzo/cnd/m4a/stream/R-hYM3BqTbA" {
		t.Fatalf("high: %v", high)
	}
}

func TestQuotaUsedUpAndMissingEverywhere(t *testing.T) {
	s, f := newTest(func(r *http.Request) (*http.Response, error) {
		u := r.URL.String()
		switch {
		case strings.Contains(u, "/api/v1/stream/add"):
			return resp(200, map[string]any{"queued": []any{}}), nil
		case strings.Contains(u, "/api/v1/stream?"):
			return resp(429, map[string]any{}), nil
		}
		return resp(404, "{}"), nil
	})
	if w := do(t, s, "/"+testKey+"/stream/dQw4w9WgXcQ"); w.Code != 404 {
		t.Fatalf("status %d", w.Code)
	}
	queued := false
	for _, c := range f.Calls() {
		queued = queued || strings.Contains(c.URL, "/api/v1/stream/add")
	}
	if !queued {
		t.Fatal("not queued")
	}
}
