package addon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFrontendLastwaveByHost(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("melo.example.com")
	s.LastwaveHosts = ParseHosts(" LastWave.Example.com , www.lastwave.example.com.")
	for _, host := range []string{"lastwave.example.com", "LASTWAVE.example.com:443", "www.lastwave.example.com"} {
		if w := landing(t, s, host, nil); !bytes.Equal(w.Body.Bytes(), lastwaveHTML) {
			t.Fatalf("%s: want LastWave page", host)
		}
	}
	if w := landing(t, s, "melo.example.com", nil); !bytes.Equal(w.Body.Bytes(), meloHTML) {
		t.Fatal("Melo host must keep the Melo page")
	}
	if w := landing(t, s, "addon.example.com", nil); !bytes.Equal(w.Body.Bytes(), landingHTML) {
		t.Fatal("other host must keep the BitChord page")
	}
	if w := landing(t, s, "127.0.0.1:8787", map[string]string{"X-Forwarded-Host": "lastwave.example.com"}); !bytes.Equal(w.Body.Bytes(), lastwaveHTML) {
		t.Fatal("X-Forwarded-Host should select LastWave")
	}
}

func TestFrontendLastwaveByHeader(t *testing.T) {
	s := New()
	s.MeloHosts = ParseHosts("")
	s.LastwaveHosts = ParseHosts("")
	for _, v := range []string{"lastwave", " LastWave "} {
		if w := landing(t, s, "127.0.0.1:8787", map[string]string{FrontendHeader: v}); !bytes.Equal(w.Body.Bytes(), lastwaveHTML) {
			t.Fatalf("X-Addon-Frontend: %q should select LastWave", v)
		}
	}
}

func TestLastwavePageBranding(t *testing.T) {
	for _, want := range []string{"<title>LastWave", "Add it in LastWave", "/manifest.json", "/usage", "#C6F100"} {
		if !bytes.Contains(lastwaveHTML, []byte(want)) {
			t.Fatalf("lastwave.html missing %q", want)
		}
	}
	for _, banned := range []string{"BitChord", "Melo"} {
		if bytes.Contains(lastwaveHTML, []byte(banned)) {
			t.Fatalf("lastwave.html must not mention %s", banned)
		}
	}
}

func TestLastwaveDomainManifest(t *testing.T) {
	s := New()
	s.LastwaveHosts = ParseHosts("lastwave.example.com")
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
	if bc := get("addon.example.com", nil); bc.ID != "in.kouzu.muzo-data.bitchord" {
		t.Fatalf("BitChord id changed: %s", bc.ID)
	}
	for _, m := range []Manifest{get("lastwave.example.com", nil), get("127.0.0.1", map[string]string{FrontendHeader: "lastwave"})} {
		if m.ID != "in.kouzu.muzo-data.lastwave" {
			t.Fatalf("want LastWave id, got %s", m.ID)
		}
		if len(m.Settings) != 1 || m.Settings[0].Options[0].Value != "lossless" {
			t.Fatal("LastWave needs the quality setting, lossless first")
		}
		if strings.Contains(m.Description, "BitChord") || strings.Contains(m.Description, "Melo") {
			t.Fatal("LastWave manifest must not mention other apps")
		}
	}
}
