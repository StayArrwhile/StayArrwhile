# Installing StayArrwhile

StayArrwhile is one Docker image holding one program: the API, the web app, the job runner and the scheduler. It needs two volumes and one port.

| | |
|---|---|
| Image | `stayarrwhile/stayarrwhile` on Docker Hub, and `ghcr.io/stayarrwhile/stayarrwhile` on GitHub's registry (Alpine, runs as user 1000, about 166 MiB of files with ffmpeg and alass) |
| Architectures | `linux/amd64` and `linux/arm64` (Raspberry Pi 4/5 and other 64-bit ARM boards) |
| Port | `6262` (web app and every API) |
| `/config` | the database, `secret.key`, `config.yaml`, logs, backups, the artwork cache |
| `/media` | your library *and* your downloads, on one filesystem, so imports can hardlink |
| Memory | about 25 MB at start, under 150 MB with a 10,000-title library |

## 1. Get the image

Every release is published on Docker Hub as `stayarrwhile/stayarrwhile`, and on GitHub's registry as `ghcr.io/stayarrwhile/stayarrwhile`, for `linux/amd64` and `linux/arm64`, signed by the project's own workflow. Docker downloads it the first time you start it, so there's nothing to do here.

| Tag | What it is |
|---|---|
| `latest` | The newest release |
| `X.Y` | The newest release of that line |
| `vX.Y.Z` and `X.Y.Z` | Exactly that release: pin one to choose when you upgrade |

**On Windows with a NAS share**, the release's bundle can set it all up instead: double-click `install.cmd`, which mounts the share over SMB and pulls the image by its exact digest. See [deploy/windows/README.md](../deploy/windows/README.md).

### Or build it yourself

Build it on the machine that runs it, or on another and copy it over:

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

For a Raspberry Pi, build `linux/arm64` (`docker buildx build --platform linux/arm64 -f deploy/Dockerfile -t stayarrwhile:latest --load .`), then save and load it as above. [deploy/docker-compose.yml](../deploy/docker-compose.yml) builds it from this repository and starts it in one go: `docker compose -f deploy/docker-compose.yml up -d`.

## 2. Run it with Compose

Save one of these as `docker-compose.yml` in a folder of its own. With an image you built, use `image: stayarrwhile:latest`.

### Media on this machine

Change `/path/to/media` to the folder that holds your library and your finished downloads (on Windows, a folder such as `D:\Media`).

```yaml
services:
  stayarrwhile:
    image: stayarrwhile/stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London          # your time zone
    volumes:
      - config:/config           # settings, database and backups
      - /path/to/media:/media    # your library and finished downloads
    mem_limit: 512m

volumes:
  config:
    name: stayarrwhile-config
```

One folder for both lets imports hardlink instead of copying. StayArrwhile runs as user `1000`, which must be able to write that folder.

### Media on a NAS share

Use this file for a share: Docker mounts it from the details below, so there's nothing to mount on the machine first, and it works on Docker Desktop too. Put your share's path in `device`.

```yaml
services:
  stayarrwhile:
    image: stayarrwhile/stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London          # your time zone
    volumes:
      - config:/config           # settings, database and backups
      - media:/media             # your NAS share
    mem_limit: 512m

volumes:
  config:
    name: stayarrwhile-config
  media:
    driver: local
    driver_opts:
      type: cifs
      device: //nas/share/Media  # the share that holds your Movies, TV and Music
      o: "username=${NAS_USER},password=${NAS_PASSWORD},vers=3.0,uid=1000,gid=1000,file_mode=0664,dir_mode=0775"
```

Then save the share's login, the one File Explorer or Finder uses, beside it in a file called `.env`:

```text
NAS_USER=your-share-user
NAS_PASSWORD=your-share-password
```

- **Keep `.env` to yourself:** it holds the password. A password with a comma in it won't work.
- **On Windows,** the [installer](../deploy/windows/README.md) can do all of this for you, and keeps the password in Docker instead of a file.

<sub>On Windows, save the files from Notepad as **All files**, so they don't end in `.txt`.</sub>

### Start it

```bash
docker compose up -d
```

Open `http://<host>:6262`. A fresh install goes straight to **first-run setup**: the owner account, media servers (Jellyfin, Plex), download clients, bringing an existing *arr library over (read-only), and paths and naming. Every step after the first can be skipped and done later in Settings.

**Without Compose,** one command does the same with the media on the machine itself:

```bash
docker run -d --name stayarrwhile --restart unless-stopped -p 6262:6262 -v stayarrwhile-config:/config -v /path/to/media:/media stayarrwhile/stayarrwhile:latest
```

Docker Desktop's own **Run** button keeps `/config` in a volume with no name, which the next version's container won't use: give it the named volume, as here.

### Update

`docker compose pull`, then `docker compose up -d`. Without Compose: `docker pull stayarrwhile/stayarrwhile:latest`, then `docker rm -f stayarrwhile` and the same `docker run`. Settings stay in the `stayarrwhile-config` volume, and StayArrwhile saves a "Before update" backup before any change to its database ([upgrade-and-backup.md](upgrade-and-backup.md)). `latest` follows the newest release; pin a `vX.Y.Z` tag to choose when you update.

### From the release bundle

For a server with no internet, or to keep each release's own compose file and pin it by version. Copy the release's zip to your server and open a terminal where it is. The offline zip (64-bit x86 only) carries the image; the other downloads it from Docker Hub.

1. **Unzip it:**
   ```sh
   unzip stayarrwhile-<version>-windows-amd64.zip -d stayarrwhile
   cd stayarrwhile
   ```
   With the offline zip, unzip `stayarrwhile-<version>-windows-amd64-offline.zip` instead, and load the image it carries: `docker load -i stayarrwhile-<version>-windows-amd64.tar.gz`.
2. **Make its settings file**, `.env`, and a folder for backups. Change `Europe/London` to your time zone:
   ```sh
   mkdir -p backups
   printf 'STAYARR_IMAGE=stayarrwhile/stayarrwhile:<version>\nSTAYARR_BACKUPS_DIR=./backups\nTZ=Europe/London\n' > .env
   ```
   With the offline zip, the image you loaded is `stayarrwhile:<version>`: write `STAYARR_IMAGE=stayarrwhile:<version>` instead.
3. **Point it at your media.** Change `/srv/media` to the folder that holds your `Movies`, `TV` and `Music`:
   ```sh
   docker volume create --driver local --opt type=none --opt o=bind --opt device=/srv/media stayarrwhile-media
   ```
4. **Start it:** `docker compose -p stayarrwhile --env-file .env up -d`. Run `docker ps` until it shows `healthy` (about 30 seconds), then open `http://<host>:6262`. User `1000` needs to be able to write your media folders and `backups` (`sudo chown 1000:1000 backups`).

**To upgrade,** copy the new `docker-compose.yml` over the old one, set `STAYARR_IMAGE` in `.env` to the new version (from the offline zip, `docker load` its image first and use `stayarrwhile:<version>`), then run the same `docker compose` command. If the port is taken, set `STAYARR_HOST_PORT` in `.env`.

### Users and permissions

- The container runs as `1000:1000`. It must be able to read and write `/config` (the named volume above starts out owned by that user), and to write your root folders (imports rename and hardlink there). To run it as another user, set `user:` and give it a `/config` folder that user owns, such as `./config:/config`, instead of the volume.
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
| `STAYARR_TRUSTED_PROXIES` | *(empty)* | A reverse proxy in another container or on another machine, whose forwarded headers are believed once **Trust reverse-proxy headers** is on: the proxy's own address, e.g. `192.0.2.2` (several separated by commas; a range must hold only proxies). Empty: 127.0.0.1 only ([Behind a reverse proxy](reverse-proxy.md)) |
| `STAYARR_CONFIG` | `/config` | Database, key, logs, backups |
| `STAYARR_MEDIA` | `/media` | The disk meter's folder; parent of the default root folders |
| `STAYARR_MEDIA_SOURCE` | *(empty)* | The media folder by the names other machines use, `\|`-separated, e.g. `//nas/share/Media\|P:/Media`. Paths from the old *arr apps and the download client that start with one turn into `STAYARR_MEDIA` paths by themselves (v0.1.3) |
| `STAYARR_DOWNLOADS`, `STAYARR_DOWNLOADS_SOURCE` | `/downloads`, *(empty)* | Where a download client's folder is mounted, and that folder's name on the client's machine, for the mapping suggestions in Settings · Connections (v0.1.3) |
| `STAYARR_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `TZ` | `UTC` | Schedules and times (IANA name, e.g. `Europe/London`) |

Port, bind and the trusted proxies can also be changed on Settings · General; an environment variable wins.

## What leaves the box

Nothing about your library, unless you connect it: TMDB, MusicBrainz and the Cover Art Archive (one request a second), your indexers, download clients, media servers, OpenSubtitles.com and notification channels. There is no telemetry. The update check is off and has no address until you give it one.
