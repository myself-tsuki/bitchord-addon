package addon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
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

// The backend must not change on the Melo domain: same manifest bytes.
func TestMeloDomainSameManifest(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("melo.example.com")
	get := func(host string) []byte {
		req := httptest.NewRequest(http.MethodGet, "https://"+host+"/"+testKey+"/manifest.json", nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w.Body.Bytes()
	}
	if !bytes.Equal(get("melo.example.com"), get("addon.example.com")) {
		t.Fatal("manifest differs between domains")
	}
}
