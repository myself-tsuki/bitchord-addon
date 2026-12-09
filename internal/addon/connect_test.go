package addon

import (
	"bytes"
	"testing"
)

// Every landing page offers one-click "Connect to Muzo Data": PKCE in the page,
// the code swapped at Muzo's /api/connect/token, no secret on the server.
func TestPagesHaveMuzoConnect(t *testing.T) {
	for _, page := range []struct {
		name string
		body []byte
	}{{"index.html", landingHTML}, {"melo.html", meloHTML}, {"lastwave.html", lastwaveHTML}} {
		for _, want := range []string{
			"Connect to Muzo Data",
			"https://data.kouzu.in",
			"/api/connect/authorize",
			"/api/connect/token",
			"code_challenge_method: \"S256\"",
			"code_verifier",
			"MUZO_CONNECT",
		} {
			if !bytes.Contains(page.body, []byte(want)) {
				t.Fatalf("%s missing %q", page.name, want)
			}
		}
	}
}
