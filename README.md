# Muzo Data addon for BitChord

A [BitChord](https://bitchord.kushagrasingh.in/docs) addon that searches and streams lossless FLAC / AAC from
[Muzo Data](https://data.kouzu.in). **Each listener brings their own Muzo Data API key**, so they only ever spend
their own quota. The server stores nothing: no database, no accounts, no logins.

The backend is a single Go binary (standard library only) with the key-entry pages embedded. It runs as a
normal long-lived server on a VPS or in Docker. The landing pages' design system is documented in
[DESIGN.md](DESIGN.md); product facts live in [PRODUCT.md](PRODUCT.md).

## How listeners use it

1. Create a free key in the [Muzo Data console](https://data.kouzu.in/console) (`muzo_live_…`).
2. Open your addon (e.g. `https://addon.example.com/`), paste the key and press **Copy URL**
   (optionally **Check key and quota**). The URL has the form:

   ```
   https://<your-host>/<muzo_live_...>/manifest.json
   ```
3. In BitChord: **Settings → Sources → Add an addon**, paste that URL, and save. Under the addon's name, choose **Lossless** (FLAC) or **High** (AAC).

The key travels in the URL path because BitChord addon settings can't take user input (only `quality` gets a picker).
Keep the URL private. If it leaks, roll the key in the Muzo console. The server never logs request URLs.

## What it costs the listener (Muzo quota)

| Action in BitChord | Muzo call | Credits |
| --- | --- | --- |
| Search | `/api/v1/ytm/search` (cached 10 min per key+query) | 0.25 |
| Play / download | `/api/v1/stream?id=` (not counted against the daily quota) | 0 |
| Track not in catalog | `/api/v1/stream/add` (queues it, no key) | 0 |

**No audio proxy.** `/stream` returns the direct CDN URL Muzo Data's `/api/v1/stream` gives (`losslessUrl`, or
`m4aUrl` for AAC), unchanged. BitChord's player fetches the audio straight from the Muzo CDN; no audio bytes pass
through this addon, so hosting needs almost no bandwidth.

If the resolver refuses because the listener's daily quota is used up (429), or can't be reached, the addon still
hands out a direct URL: the same `/muzo/cnd/...` link on one of Muzo's open CDN nodes, confirmed with a 1-byte request.
Only searches wait for the 00:00 UTC reset.

## Routes

| Route | Purpose |
| --- | --- |
| `GET /` | Key entry page that builds the addon URL (runs in the browser) |
| `GET /assets/fonts/<name>.woff2` | The pages' self-hosted display face (Archivo, SIL OFL 1.1) |
| `GET /health` | Liveness |
| `GET /<key>/manifest.json` | BitChord manifest (`search`, `stream`, quality picker) |
| `GET /<key>/search?q=&quality=` | BitChord search |
| `GET /<key>/stream/<videoId>?quality=` | Muzo's direct FLAC URL first, AAC fallback |
| `GET /<key>/usage` | The key's quota (numbers only) |

## Run on a VPS

### Binary + systemd

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /usr/local/bin/muzo-addon ./cmd/addon
```

`/etc/systemd/system/muzo-addon.service`:

```ini
[Unit]
Description=Muzo Data addon for BitChord
After=network-online.target

[Service]
Environment=PORT=8787
ExecStart=/usr/local/bin/muzo-addon
Restart=always
DynamicUser=yes

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload && sudo systemctl enable --now muzo-addon
```

### Docker

```bash
docker build -t muzo-bitchord-addon .
docker run -d --name muzo-addon --restart unless-stopped -p 8787:8787 muzo-bitchord-addon
```

Or `docker compose up -d`. The image is a static Go binary on `distroless/static` (no shell), runs as non-root and
has a `HEALTHCHECK` (`/addon -healthcheck`).

BitChord needs **HTTPS**, so put the server behind a TLS reverse proxy (Caddy, Nginx or Traefik) and give listeners
that `https://` address. Example Caddyfile:

```
addon.example.com {
  reverse_proxy 127.0.0.1:8787
}
```

`render.yaml` (Render, Docker runtime) is also included if you prefer a managed host.

### Second domain with the Melo front end

One server process, two domains. The BitChord domain gets `web/index.html` and the BitChord manifest
(`in.kouzu.muzo-data.bitchord`). The Melo domain gets `web/melo.html` and a Melo manifest
(`in.kouzu.muzo-data.melo`, following [Melo's add-on spec](https://github.com/aarush-io/melo/blob/main/docs/ADDONS.md)).
Search, stream and usage behave identically on both. Listeners add the Melo URL in **Settings → Add-ons**.

The Nginx header (or `MELO_HOSTS`) now also picks the manifest, so it must be set for **every** path on the Melo
domain (the `location /` block below does that). Melo caches manifests for 10 minutes, so after changing the
setup, re-add the add-on in Melo or wait 10 minutes.

The server shows the Melo page when **either** of these is true:

- Nginx sends `X-Addon-Frontend: melo` (recommended, no restart needed), or
- the request's `Host` / `X-Forwarded-Host` is listed in the `MELO_HOSTS` env var
  (comma-separated, e.g. `MELO_HOSTS=melo.example.com,www.melo.example.com`).

1. Point the new domain's DNS (A/AAAA record) at the VPS.
2. Add a second Nginx server block. Keep the existing BitChord block as it is:

   ```nginx
   # /etc/nginx/sites-available/melo-addon
   server {
       listen 80;
       server_name melo.example.com;

       location / {
           proxy_pass http://127.0.0.1:8787;          # the same backend as BitChord
           proxy_http_version 1.1;
           proxy_set_header Host $host;
           proxy_set_header X-Forwarded-Proto $scheme;
           proxy_set_header X-Addon-Frontend melo;    # serve the Melo page at /
           access_log off;                           # URLs contain listeners' API keys
       }
   }
   ```

3. Enable it and get HTTPS:

   ```bash
   sudo ln -s /etc/nginx/sites-available/melo-addon /etc/nginx/sites-enabled/
   sudo nginx -t && sudo systemctl reload nginx
   sudo certbot --nginx -d melo.example.com
   ```

4. Open `https://melo.example.com/`. It should show the Melo page, and the addon URL it builds uses that domain.
   The BitChord domain is unchanged.

Using `MELO_HOSTS` instead of the header: add `Environment=MELO_HOSTS=melo.example.com` to the systemd unit (or
`-e MELO_HOSTS=...` with Docker) and keep `proxy_set_header Host $host;` in Nginx.

## Develop

```bash
go run ./cmd/addon            # http://localhost:8787  (PORT to change)
go test ./...                 # upstream mocked, no key needed
npm run check                 # gofmt + go vet + go test
```

Go 1.22+, no third-party modules.

## Layout

```
cmd/addon/main.go             server entry: PORT, timeouts, graceful shutdown, -healthcheck
internal/addon/addon.go       routes, Muzo calls, search cache, open-CDN fallback
internal/addon/web/index.html BitChord landing page (embedded into the binary)
internal/addon/web/melo.html  Melo landing page (same design system, own colours)
internal/addon/web/fonts/     self-hosted Archivo subsets + OFL licence, served from /assets/fonts/
internal/addon/addon_test.go  tests with a fake Muzo upstream
```

## Notes

- **BitChord addon auth (`bitchordAuth`) isn't enabled.** Access is already limited by each listener's own Muzo key,
  so BitChord shows a small "Outdated addon" note under the source. Playback isn't affected.
- Track ids are YouTube video ids. Searches use `filter=songs`, so they return album (ATV) audio.
