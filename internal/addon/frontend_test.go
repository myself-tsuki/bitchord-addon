package addon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func landing(t *testing.T, s *Server, host string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "https://"+host+"/", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestFrontendDefaultsToBitChord(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("")
	w := landing(t, s, "addon.example.com", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), landingHTML) {
		t.Fatalf("want BitChord page, got %d", w.Code)
	}
}

func TestFrontendMeloByHost(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts(" Melo.Example.com , www.melo.example.com.")
	for _, host := range []string{"melo.example.com", "MELO.example.com:443", "www.melo.example.com"} {
		if w := landing(t, s, host, nil); !bytes.Equal(w.Body.Bytes(), meloHTML) {
			t.Fatalf("%s: want Melo page", host)
		}
	}
	if w := landing(t, s, "addon.example.com", nil); !bytes.Equal(w.Body.Bytes(), landingHTML) {
		t.Fatal("other host must keep the BitChord page")
	}
	if w := landing(t, s, "127.0.0.1:8787", map[string]string{"X-Forwarded-Host": "melo.example.com"}); !bytes.Equal(w.Body.Bytes(), meloHTML) {
		t.Fatal("X-Forwarded-Host should select Melo")
	}
}

func TestFrontendMeloByHeader(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("")
	w := landing(t, s, "127.0.0.1:8787", map[string]string{FrontendHeader: "melo"})
	if !bytes.Equal(w.Body.Bytes(), meloHTML) {
		t.Fatal("X-Addon-Frontend: melo should select Melo")
	}
	if v := w.Header().Get("Vary"); v == "" {
		t.Fatal("landing page must send Vary")
	}
}

func TestMeloPageBranding(t *testing.T) {
	for _, want := range []string{"<title>Melo", "Add it in Melo", "/manifest.json", "/usage"} {
		if !bytes.Contains(meloHTML, []byte(want)) {
			t.Fatalf("melo.html missing %q", want)
		}
	}
	if bytes.Contains(meloHTML, []byte("BitChord")) {
		t.Fatal("melo.html must not mention BitChord")
	}
}

// The Melo domain gets its own manifest id; BitChord's manifest is unchanged.
func TestMeloDomainManifest(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("melo.example.com")
	get := func(host string, h map[string]string) Manifest {
		req := httptest.NewRequest(http.MethodGet, "https://"+host+"/"+testKey+"/manifest.json", nil)
		for k, v := range h {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		var m Manifest
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	bc := get("addon.example.com", nil)
	if bc.ID != "in.kouzu.muzo-data.bitchord" {
		t.Fatalf("BitChord id changed: %s", bc.ID)
	}
	for _, m := range []Manifest{get("melo.example.com", nil), get("127.0.0.1", map[string]string{FrontendHeader: "melo"})} {
		if m.ID != "in.kouzu.muzo-data.melo" {
			t.Fatalf("want Melo id, got %s", m.ID)
		}
		if len(m.Settings) != 1 || m.Settings[0].Key != "quality" || len(m.Settings[0].Options) < 2 || m.Settings[0].Options[0].Value != "lossless" {
			t.Fatal("Melo needs a quality setting with 2+ options, lossless first")
		}
		if strings.Contains(m.Description, "BitChord") {
			t.Fatal("Melo manifest must not mention BitChord")
		}
	}
}
