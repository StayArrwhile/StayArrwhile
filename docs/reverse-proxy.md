# Behind a reverse proxy

StayArrwhile serves everything on one port: the web app, `/api/v1`, the live-updates stream (`/api/v1/events`, Server-Sent Events), the compatibility APIs (`/api/v3`, `/sonarr`, `/radarr`, `/prowlarr`) and the feeds (`/feeds`). A proxy only has to pass one site through, with two things to get right:

1. **Don't buffer `/api/v1/events`.** It is a long-lived stream; a buffering proxy delays every live update (progress bars, job status). StayArrwhile sends `X-Accel-Buffering: no`, which nginx honours; others need the setting below.
2. **Allow long reads** on that path (StayArrwhile sends a heartbeat every 25 s; a 60 s or longer read timeout is enough).

Then, in Settings · General:

- set **Public URL** to the address people use (it goes into links such as the iCal feed);
- turn on **Trust reverse-proxy headers** only when the proxy runs on the same host (StayArrwhile then reads `X-Forwarded-For` and `X-Forwarded-Proto`, from 127.0.0.1 only), so sign-in limits apply per real client and cookies are marked Secure over HTTPS;
- bind to `127.0.0.1` (`STAYARR_BIND`) if the proxy is on the same host, so the plain port isn't reachable from the network.

State-changing requests must come from the same origin (CSRF check on `Origin`). A proxy that rewrites the `Host` header must pass the original through (`proxy_set_header Host $host` in nginx).

## nginx

```nginx
server {
    listen 443 ssl;
    server_name stayarr.home.lan;
    # ssl_certificate / ssl_certificate_key …

    client_max_body_size 4g;          # backup uploads (System · Backups)

    location / {
        proxy_pass http://127.0.0.1:6262;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location /api/v1/events {
        proxy_pass http://127.0.0.1:6262;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
```

### Under a sub-path

Set `STAYARR_URL_BASE=/stayarr` and proxy that prefix unchanged (no trailing slash on `proxy_pass`, so the path is kept):

```nginx
location /stayarr/ {
    proxy_pass http://127.0.0.1:6262;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
}
location /stayarr/api/v1/events {
    proxy_pass http://127.0.0.1:6262;
    proxy_buffering off;
    proxy_read_timeout 1h;
}
```

Compatible apps then use `https://stayarr.home.lan/stayarr` (Radarr), `…/stayarr/sonarr` (Sonarr) and `…/stayarr/prowlarr`.

## Caddy

Caddy flushes streams by itself:

```caddy
stayarr.home.lan {
    reverse_proxy 127.0.0.1:6262 {
        flush_interval -1
    }
    request_body {
        max_size 4GB
    }
}
```

Under a sub-path: `handle /stayarr/* { reverse_proxy 127.0.0.1:6262 }` with `STAYARR_URL_BASE=/stayarr`.

## Traefik (Docker labels)

```yaml
services:
  stayarrwhile:
    image: stayarrwhile:latest
    labels:
      - traefik.enable=true
      - traefik.http.routers.stayarr.rule=Host(`stayarr.home.lan`)
      - traefik.http.routers.stayarr.entrypoints=websecure
      - traefik.http.routers.stayarr.tls=true
      - traefik.http.services.stayarr.loadbalancer.server.port=6262
```

Traefik streams Server-Sent Events without buffering by default. If you add a buffering middleware, keep it off `/api/v1/events`.

A proxy in another container reaches StayArrwhile from its container address, not from 127.0.0.1, so the forwarded headers aren't trusted even with the setting on: sign-in limits then count per proxy rather than per client, and the session cookie isn't marked Secure (it stays HttpOnly and SameSite=Lax). Run the proxy on the host network, or accept that trade-off on a home LAN.

## Checking it

- `https://<your address>/api/v1/health` answers `{"status":"ok"}`.
- Run the self-test (Settings · General · Run now on "Self-test"): its 12 segments should fill one by one. If they all appear at once at the end, the proxy is buffering the event stream.
- Anything wrong is in System · Logs, with the request path and status.
