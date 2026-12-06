# Installing StayArrwhile

StayArrwhile is one Docker image holding one program: the API, the web app, the job runner and the scheduler. It needs two volumes and one port.

| | |
|---|---|
| Image | `stayarrwhile` (built from this repository; Alpine, runs as user 1000, about 166 MiB of files with ffmpeg and alass) |
| Architectures | `linux/amd64` and `linux/arm64` (Raspberry Pi 4/5 and other 64-bit ARM boards) |
| Port | `6262` (web app and every API) |
| `/config` | the database, `secret.key`, `config.yaml`, logs, backups, the artwork cache |
| `/media` | your library *and* your downloads, on one filesystem, so imports can hardlink |
| Memory | about 25 MB at start, under 150 MB with a 10,000-title library |

## 1. Build the image

There is no public registry: build it on the machine that runs it, or on another and copy it over.

```bash
make docker                     # this machine's architecture → stayarrwhile:<version> and :latest
make docker-multi               # amd64 and arm64 (needs Docker buildx with QEMU, as Docker Desktop has)
```

To move an image to another host without a registry:

```bash
docker save stayarrwhile:latest | gzip > stayarrwhile.tar.gz
# on the other host
gunzip -c stayarrwhile.tar.gz | docker load
```

For a Raspberry Pi, build `linux/arm64` (`docker buildx build --platform linux/arm64 -f deploy/Dockerfile -t stayarrwhile:latest --load .`), then save and load it as above.

**On Windows with Docker Desktop**, use the bundle instead. `deploy/windows/build-bundle.ps1` packs the release into one zip. On the other PC, double-click `install.cmd` to install or upgrade, with the media share mounted over SMB. See [deploy/windows/README.md](../deploy/windows/README.md).

## 2. Run it with Compose

Start from [deploy/docker-compose.yml](../deploy/docker-compose.yml):

```yaml
services:
  stayarrwhile:
    image: stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    user: "1000:1000"            # the user that owns your media
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London
    volumes:
      - ./config:/config
      - /srv/media:/media        # library and downloads under one mount
```

```bash
docker compose -f deploy/docker-compose.yml up -d
```

Open `http://<host>:6262`. A fresh install goes straight to **first-run setup**: the owner account, media servers (Jellyfin, Plex), download clients, bringing an existing *arr library over (read-only), and paths and naming. Every step after the first can be skipped and done later in Settings.

### Users and permissions

- The container runs as `1000:1000` unless you set `user:`. It must be able to read and write `/config`, and to write your root folders (imports rename and hardlink there).
- `/media` should hold both the library and the download clients' folders on **one filesystem**: then an import is a hardlink (instant, no extra space). Across filesystems StayArrwhile copies and checks the size instead. System · Health says which you have ("hardlinks OK").
- If a download client runs in another container and sees its downloads under another path, add a remote path mapping in Settings · Connections.

### Healthcheck

The image's healthcheck runs `stayarrwhile healthcheck`, which asks `http://127.0.0.1:6262/api/v1/health`. That answers `200` once the server is up *and* its database answers, and `503` if the database doesn't. `docker ps` shows `healthy` about 30 s after the start. Behind a proxy, point its health probe at the same path.

## 3. After setup

1. **TMDB key** (Settings · General · Metadata): free from themoviedb.org. Checked, then stored encrypted.
2. **Indexers** (Indexers): Newznab, Torznab or a bundled Cardigann definition; FlareSolverr for challenge-protected sites.
3. **Download clients** (Settings · Connections): qBittorrent and SABnzbd, each tested before it's saved.
4. **Media servers** (Settings · Connections): Jellyfin and Plex, with library mapping so imports refresh just that folder.
5. **Backups** run daily at 03:00 and keep 14 (System · Backups). Read [upgrade-and-backup.md](upgrade-and-backup.md).

### Forgot the owner password?

There is no reset on the web page: a reset anyone could reach over the network would be a way in. Run one from the box itself (v0.4.1):

```sh
docker exec -it stayarrwhile stayarrwhile reset-owner
```

It prints a new password once (five groups of four letters and digits). Sign in with it and choose your own in Account. Every place the owner was signed in is signed out, and a sign-in lock from wrong tries is lifted. To choose the password yourself, pipe it in: `stayarrwhile reset-owner --password-stdin` reads one line (12 characters or more). It is never taken as an argument, which would show in the process list and the shell's history.

Household members who forget theirs ask the owner, who resets them in Settings · People. The sign-in page says so.

## Configuration

Environment variables override `/config/config.yaml`:

| Variable | Default | |
|---|---|---|
| `STAYARR_PORT` | `6262` | Web app and APIs |
| `STAYARR_BIND` | `0.0.0.0` | `127.0.0.1` behind a reverse proxy on the same host |
| `STAYARR_URL_BASE` | *(empty)* | e.g. `/stayarr` when served under a sub-path |
| `STAYARR_TRUSTED_PROXIES` | *(empty)* | A reverse proxy in another container or on another machine, whose forwarded headers are believed once **Trust reverse-proxy headers** is on: the proxy's own address, e.g. `172.30.0.2` (several separated by commas; a range must hold only proxies). Empty: 127.0.0.1 only ([Behind a reverse proxy](reverse-proxy.md)) |
| `STAYARR_CONFIG` | `/config` | Database, key, logs, backups |
| `STAYARR_MEDIA` | `/media` | The disk meter's folder; parent of the default root folders |
| `STAYARR_MEDIA_SOURCE` | *(empty)* | The media folder by the names other machines use, `\|`-separated, e.g. `//nas/share/Media\|P:/Media`. Paths from the old *arr apps and the download client that start with one turn into `STAYARR_MEDIA` paths by themselves (v0.1.3) |
| `STAYARR_DOWNLOADS`, `STAYARR_DOWNLOADS_SOURCE` | `/downloads`, *(empty)* | Where a download client's folder is mounted, and that folder's name on the client's machine, for the mapping suggestions in Settings · Connections (v0.1.3) |
| `STAYARR_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `TZ` | `UTC` | Schedules and times (IANA name, e.g. `Europe/London`) |

Port, bind and the trusted proxies can also be changed on Settings · General; an environment variable wins.

## What leaves the box

Nothing about your library, unless you connect it: TMDB, MusicBrainz and the Cover Art Archive (one request a second), your indexers, download clients, media servers, OpenSubtitles.com and notification channels. There is no telemetry. The update check is off and has no address until you give it one.
