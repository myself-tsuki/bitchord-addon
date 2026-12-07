# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Listeners who use the BitChord or Melo music apps and want lossless playback. They arrive on the add-on's landing page, usually once, with a Muzo Data API key (or about to create one), on a phone or a laptop. Their job: turn the key into a private add-on URL, paste it into their app, and pick a quality. (Inferred from the README and the pages' copy; device mix not measured.)

Secondary: the self-hoster (the repo owner) who runs the Go server on a VPS behind Nginx/Caddy and serves both domains.

## Product Purpose

A bring-your-own-key add-on that searches Muzo Data and hands BitChord or Melo a direct FLAC (up to 24-bit) or AAC 256 kbps stream URL. Success: a listener goes from key to a working source in their app in under a minute, without leaking the key.

## Positioning

- Each listener spends only their own Muzo quota; the server stores nothing (no database, accounts or logins) and never logs request URLs.
- No audio proxy: playback streams straight from the Muzo CDN; the add-on only finds the track and returns its link.
- Searches cost 0.25 credit; playback costs 0. When the daily quota (429) runs out, playback keeps working through open CDN nodes; only search waits for the 00:00 UTC reset.

## Operating Context

- Key format `muzo_live_…`, created free in the Muzo Data console (https://data.kouzu.in/console).
- Add-on URL: `https://<host>/<key>/manifest.json`. It contains the key, so it is private; if it leaks, roll the key in the console.
- BitChord: Settings → Sources → Add an addon, paste, save, then pick Lossless (FLAC) or High (AAC) under the addon's name.
- Melo: Settings → Add-ons, paste; pick Lossless or High in the add-on's quality picker; optionally turn on Direct Source Stream with streaming quality Lossless.
- Optional check: `GET /<key>/usage` returns remainingToday, dailyLimit and tier.

## Capabilities and Constraints

- Two landing pages served by one Go binary via go:embed: `internal/addon/web/index.html` (BitChord) and `internal/addon/web/melo.html` (Melo). Plain HTML/CSS/JS, no framework, no build step, no external requests beyond links.
- The key is never stored: no localStorage, cookies or analytics.
- Tests: melo.html must contain `<title>Melo`, `Add it in Melo`, `/manifest.json`, `/usage` and must never contain the word BitChord.

## Brand Commitments

- Product names: BitChord, Melo, Muzo Data. Footer disclaimers: not affiliated with BitChord, Apple or Muzo Data (BitChord page); not affiliated with Muzo Data, Spotify, YouTube or Google (Melo page).
- The user asked for a full redesign (Dec 2026): new layout, language and colors, nothing from the earlier wordmark-sign look. No colors are binding.

## Evidence on Hand

No logos, screenshots, testimonials or user counts. Do not invent user numbers, reviews or app screenshots presented as real.

## Product Principles

1. One job per page: key in, URL out, into the app.
2. Privacy is shown, not claimed vaguely: say exactly where the key goes and where it doesn't.
3. Be honest about cost and limits (credits, quota reset, what keeps working).
4. Same mechanism for both apps; each page speaks only of its own app.

## Accessibility & Inclusion

WCAG AA contrast, keyboard-operable key field and copy action, live-region status messages, reduced-motion support.
