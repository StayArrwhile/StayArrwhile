# Behind a reverse proxy

StayArrwhile serves everything on one port: the web app, `/api/v1`, the live-updates stream (`/api/v1/events`, Server-Sent Events), the compatibility APIs (`/api/v3`, `/sonarr`, `/radarr`, `/prowlarr`) and the feeds (`/feeds`). A proxy only has to pass one site through, with two things to get right:

1. **Don't buffer `/api/v1/events`.** It is a long-lived stream; a buffering proxy delays every live update (progress bars, job status). StayArrwhile sends `X-Accel-Buffering: no`, which nginx honours; others need the setting below.
2. **Allow long reads** on that path (StayArrwhile sends a heartbeat every 25 s; a 60 s or longer read timeout is enough).

Then, in Settings · General:

- set **Public URL** to the address people use (it goes into links such as the iCal feed);
- turn on **Trust reverse-proxy headers**, so sign-in limits apply per real client and cookies are marked Secure over HTTPS. StayArrwhile then reads `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` from 127.0.0.1, and from a proxy in another container or on another machine once it's in **Trusted proxies** ([see below](#a-proxy-in-another-container-or-on-another-machine)). Anyone else's are ignored;
- bind to `127.0.0.1` (`STAYARR_BIND`) if the proxy is on the same host, so the plain port isn't reachable from the network.

State-changing requests must come from the same origin (CSRF check on `Origin`). A proxy that rewrites the `Host` header must pass the original through (`proxy_set_header Host $host` in nginx), or send it as `X-Forwarded-Host` from a trusted proxy.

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

Traefik runs in its own container, so it needs listing in **Trusted proxies** (next section).

## A proxy in another container or on another machine

Such a proxy reaches StayArrwhile from its own address, not from 127.0.0.1, so its forwarded headers are ignored until you list it. Until then, every visitor looks like the proxy: sign-in limits count per proxy, so a stranger guessing passwords locks everyone out, yourself included, and the session cookie isn't marked Secure (it stays HttpOnly and SameSite=Lax).

List it in Settings · General · Security · **Trusted proxies**, with **Trust reverse-proxy headers** on: its address (`192.0.2.10`), or the range of the Docker network it shares with StayArrwhile (`172.18.0.0/16`). Separate several with commas. To find the range of a Docker network (here one called `proxy`):

```sh
docker network inspect proxy --format '{{range .IPAM.Config}}{{.Subnet}}{{end}}'
```

Or set it where StayArrwhile is started; the variable then wins over the page:

```yaml
services:
  stayarrwhile:
    environment:
      - STAYARR_TRUSTED_PROXIES=172.18.0.0/16
```

List only proxies. Anything listed can say who the client is, so `0.0.0.0/0` and `::/0` (every address) are refused. With a chain of proxies (a CDN in front of Traefik, say), list each one: StayArrwhile reads `X-Forwarded-For` from the right and takes the first address that isn't a trusted proxy.

## Checking it

- `https://<your address>/api/v1/health` answers `{"status":"ok"}`.
- Run the self-test (Settings · General · Run now on "Self-test"): its 12 segments should fill one by one. If they all appear at once at the end, the proxy is buffering the event stream.
- Anything wrong is in System · Logs, with the request path and status.
