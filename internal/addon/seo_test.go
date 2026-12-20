package addon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

var titleRe = regexp.MustCompile(`<title>[^<]+</title>`)

// samePage reports whether body is page rendered for some origin: same title,
// no placeholder left, and identical once the origin is put back.
func samePage(body, page []byte) bool {
	t := titleRe.Find(page)
	if t == nil || !bytes.Contains(body, t) || bytes.Contains(body, []byte(originToken)) {
		return false
	}
	m := regexp.MustCompile(`<link rel="canonical" href="([^"]+)/">`).FindSubmatch(body)
	if m == nil {
		return false
	}
	return bytes.Equal(body, renderPage(page, string(m[1])))
}

func TestPagesHaveSEOMetadata(t *testing.T) {
	pages := []struct {
		name, host, app string
		body            []byte
	}{
		{"index.html", "addon.example.com", "BitChord", landingHTML},
		{"melo.html", "melo.example.com", "Melo", meloHTML},
		{"lastwave.html", "lastwave.example.com", "LastWave", lastwaveHTML},
		{"beatboss.html", "beatboss.example.com", "BeatBoss", beatbossHTML},
	}
	descs := map[string]bool{}
	s := New()
	s.MeloHosts = ParseHosts("melo.example.com")
	s.LastwaveHosts = ParseHosts("lastwave.example.com")
	s.BeatbossHosts = ParseHosts("beatboss.example.com")
	descRe := regexp.MustCompile(`<meta name="description" content="([^"]+)">`)
	for _, p := range pages {
		if !bytes.Contains(p.body, []byte(`<html lang="en">`)) || !bytes.Contains(p.body, []byte(`name="viewport"`)) {
			t.Fatalf("%s needs lang and viewport", p.name)
		}
		d := descRe.FindSubmatch(p.body)
		if d == nil || !strings.Contains(string(d[1]), p.app) || descs[string(d[1])] {
			t.Fatalf("%s needs its own description naming %s", p.name, p.app)
		}
		descs[string(d[1])] = true
		w := landing(t, s, p.host, map[string]string{"X-Forwarded-Proto": "https"})
		body := w.Body.String()
		origin := "https://" + p.host
		for _, want := range []string{
			`<link rel="canonical" href="` + origin + `/">`,
			`<meta property="og:url" content="` + origin + `/">`,
			`<meta property="og:title" content="`,
			`<meta property="og:description" content="`,
			`<meta name="twitter:card" content="summary">`,
			`"url": "` + origin + `/"`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s served on %s missing %s", p.name, p.host, want)
			}
		}
		if strings.Contains(body, originToken) {
			t.Fatalf("%s: origin placeholder left in output", p.name)
		}
	}
}

func TestRequestOriginRejectsBadHost(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://x/", nil)
	req.Header.Set("X-Forwarded-Host", `evil.com"><script>`)
	if o := requestOrigin(req); strings.Contains(o, "<") || strings.Contains(o, "evil") {
		t.Fatalf("unsafe origin %q", o)
	}
}

func TestRobotsAndSitemap(t *testing.T) {
	s := New()
	for path, want := range map[string]string{"/robots.txt": "Disallow: /muzo_", "/sitemap.xml": "<loc>https://lastwave.example.com/</loc>"} {
		req := httptest.NewRequest(http.MethodGet, "https://lastwave.example.com"+path, nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
}
