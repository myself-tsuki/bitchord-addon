# Nginx Setup for BeatBoss Frontend

Copy-paste commands to serve the **BeatBoss** frontend on its own domain from the same Go backend (`127.0.0.1:8787`).

Replace `beatboss.example.com` with your actual domain.

## 1. Point DNS
Add an `A` (and/or `AAAA`) record for `beatboss.example.com` pointing to your VPS IP.

## 2. Create the Nginx site config

```bash
sudo tee /etc/nginx/sites-available/beatboss-addon > /dev/null <<'EOF'
server {
    listen 80;
    server_name beatboss.example.com;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Addon-Frontend beatboss;
        access_log off; # URLs contain listeners' API keys
    }
}
EOF
```

## 3. Enable the site & reload Nginx

```bash
sudo ln -sf /etc/nginx/sites-available/beatboss-addon /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

## 4. Enable HTTPS with Certbot

```bash
sudo certbot --nginx -d beatboss.example.com
```

## 5. Verify

```bash
curl -sI https://beatboss.example.com/ | head -n 5
curl -s https://beatboss.example.com/health
curl -s https://beatboss.example.com/ | grep -o "<title>.*</title>"
```

Expected title: `<title>BeatBoss &mdash; Muzo Data add-on</title>`.

## Optional: Use `BEATBOSS_HOSTS` instead of the header

If you prefer not to set `X-Addon-Frontend beatboss` in Nginx, pass the hostname via environment variable (systemd or Docker) and keep `proxy_set_header Host $host;`:

```bash
BEATBOSS_HOSTS=beatboss.example.com
```

Multiple domains can be comma-separated:

```bash
BEATBOSS_HOSTS=beatboss.example.com,www.beatboss.example.com
```

## Supported BeatBoss endpoints (served under `/<key>/`)

| Endpoint | Purpose |
| --- | --- |
| `GET /<key>/manifest.json` | BeatBoss manifest (`search`, `stream`, `catalog`, `lyrics`, `resolve`) |
| `GET /<key>/search?q=&limit=&quality=` | Multi-type search (`tracks`, `albums`, `artists`, `playlists`, `podcasts`) |
| `GET /<key>/stream/<videoId>?quality=` | Direct CDN URL (FLAC / AAC) |
| `GET /<key>/catalog?quality=` | Browse/home catalog |
| `GET /<key>/album/<id>?quality=` | Album details + tracks |
| `GET /<key>/artist/<id>?quality=` | Artist details + tracks/albums |
| `GET /<key>/playlist/<id>?limit=&quality=` | Playlist details + tracks |
| `GET /<key>/lyrics?id=&artist=&title=` | Synced LRC lyrics |
| `GET /<key>/resolve?title=&artist=&isrc=&durationMs=` | Track resolution by metadata |
| `GET /<key>/resolve-isrc?isrc=` | Track resolution by ISRC |
| `GET /<key>/usage` | Quota check (numbers only) |
