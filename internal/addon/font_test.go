package addon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// The landing pages load their display face from the binary, so the route must
// serve real WOFF2 bytes and must not be mistaken for a key path.
func TestFontRoute(t *testing.T) {
	s := New()
	for name := range fontAssets {
		req := httptest.NewRequest(http.MethodGet, "https://addon.example.com/assets/fonts/"+name, nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: got %d, want 200", name, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "font/woff2" {
			t.Fatalf("%s: Content-Type %q", name, ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc == "" {
			t.Fatalf("%s: font needs a Cache-Control header", name)
		}
		// Fonts load in CORS mode, so the page needs this header to use the face.
		if ao := w.Header().Get("Access-Control-Allow-Origin"); ao != "*" {
			t.Fatalf("%s: Access-Control-Allow-Origin %q", name, ao)
		}
		body := w.Body.Bytes()
		if len(body) < 1000 {
			t.Fatalf("%s: only %d bytes", name, len(body))
		}
		// WOFF2 files start with the signature "wOF2".
		if string(body[:4]) != "wOF2" {
			t.Fatalf("%s: not a WOFF2 file", name)
		}
		if got := w.Header().Get("Content-Length"); got != strconv.Itoa(len(body)) {
			t.Fatalf("%s: Content-Length %q for %d bytes", name, got, len(body))
		}
	}
}

func TestFontRouteUnknownFile(t *testing.T) {
	s := New()
	req := httptest.NewRequest(http.MethodGet, "https://addon.example.com/assets/fonts/nope.woff2", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Fatalf("unknown font: got %d, want 404", w.Code)
	}
}

// Both pages must reference the fonts the binary actually serves. The paths are
// relative ("assets/fonts/...") so the face also loads when the page is served
// through a proxy or under a sub-path.
func TestPagesReferenceServedFonts(t *testing.T) {
	for _, page := range []struct {
		name string
		body []byte
	}{{"index.html", landingHTML}, {"melo.html", meloHTML}, {"lastwave.html", lastwaveHTML}} {
		for name := range fontAssets {
			if !bytes.Contains(page.body, []byte("url(\"assets/fonts/"+name+"\")")) {
				t.Fatalf("%s does not load assets/fonts/%s relatively", page.name, name)
			}
			if bytes.Contains(page.body, []byte("url(\"/assets/fonts/"+name)) {
				t.Fatalf("%s loads %s by absolute path", page.name, name)
			}
		}
	}
}
