package addon

import (
	"bytes"
	"net/http"
	"regexp"
	"strings"
)

// originToken marks where a landing page needs its own absolute origin
// (canonical, og:url, JSON-LD). The domains are set per deploy, so the server
// fills in the origin the page is actually served from.
const originToken = "__ORIGIN__"

var hostRe = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

// requestOrigin returns e.g. "https://lastwave.example.com" for the request,
// honouring X-Forwarded-Host/Proto from the reverse proxy. Defaults to https
// except on localhost, since production always sits behind TLS.
func requestOrigin(r *http.Request) string {
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = strings.TrimSpace(strings.Split(fh, ",")[0])
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !hostRe.MatchString(host) {
		host = "localhost"
	}
	scheme := "https"
	if p := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])); p == "http" || p == "https" {
		scheme = p
	} else if r.TLS == nil {
		name := normalizeHost(host)
		if name == "localhost" || name == "127.0.0.1" || name == "::1" {
			scheme = "http"
		}
	}
	return scheme + "://" + host
}

// renderPage fills a landing page's origin placeholders.
func renderPage(page []byte, origin string) []byte {
	return bytes.ReplaceAll(page, []byte(originToken), []byte(origin))
}

// serveRobots allows the landing page and keeps listeners' key URLs
// (/muzo_.../manifest.json, /search, /stream) out of search indexes.
func serveRobots(w http.ResponseWriter, r *http.Request) {
	body := "User-agent: *\nAllow: /$\nDisallow: /muzo_\nSitemap: " + requestOrigin(r) + "/sitemap.xml\n"
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	h.Set("Vary", "Host, X-Forwarded-Host")
	_, _ = w.Write([]byte(body))
}

// serveSitemap lists the one public page of this domain.
func serveSitemap(w http.ResponseWriter, r *http.Request) {
	body := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>` + requestOrigin(r) + `/</loc></url></urlset>` + "\n"
	h := w.Header()
	h.Set("Content-Type", "application/xml; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	h.Set("Vary", "Host, X-Forwarded-Host")
	_, _ = w.Write([]byte(body))
}
