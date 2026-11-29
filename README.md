<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="assets/hero-light.png">
    <img src="assets/hero.png" width="100%" alt="StayArrwhile: a line-drawn sofa on a teal wave above the name in lowercase serif letters, with arr in brass italic and the i drawn as an anchor. Drop anchor. Stay a while.">
  </picture>
</p>

<p align="center"><b>One app instead of six.</b> Films, series and music: found, fetched, subtitled, sorted.</p>

<p align="center">
  <a href="#install"><b>Install</b></a> ·
  <a href="#upgrade">Upgrade</a> ·
  <a href="#check-a-download">Check a download</a> ·
  <a href="#found-a-bug">Found a bug?</a> ·
  <a href="SECURITY.md">Security</a> ·
  <a href="THIRD-PARTY.md">Credits and licences</a>
</p>

<br>

**StayArrwhile is the whole \*arr stack in one self-hosted app.** It does the work of Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Overseerr/Jellyseerr: it finds, grabs, imports, renames, subtitles and organises your films, series and music, and lets the household browse and ask for more. One program with the interface built in, one Docker image, one database, one place to look when something needs you.

It manages media; it doesn't play it. **Play** hands off to Plex or Jellyfin.

> [!WARNING]
> **This is a pre-release alpha, for friends.** It runs every day on one homelab, and now on yours. Expect rough edges and the odd bug, and tell me about them: that's what this repo is for.
> - Keep your old \*arr apps until you're happy. StayArrwhile's import reads from them and never writes to them.
> - It renames and moves files into your library folders, the way Radarr and Sonarr do. Back up anything you can't replace.
> - Releases land here as pre-releases. There's no source code in this repo yet; it comes with the public beta.

<br>

## What it runs on

| | |
|---|---|
| **Windows 10 or 11** with Docker Desktop (Linux containers, the default) | The Windows bundle: unzip it and double-click `install.cmd`. |
| **Any Docker host** (Linux, a NAS with Docker, a home server) | The same zip. Load the image file inside it, then start it with the bundle's `docker-compose.yml`. |
| CPU | 64-bit x86 (amd64). There's no ARM build in this release. |
| Memory | about 50 MB at rest; the bundle caps it at 512 MB. |
| Port | `6262`, for the web app and every API. |

Your media can be on the same machine or on a network share. Put the library and the download client's finished folder on **one filesystem** if you can: then an import is an instant hardlink instead of a copy.

<br>

## Install

Download `stayarrwhile-v0.4.2-windows-amd64.zip` from the [latest release](../../releases), and [check it](#check-a-download) if you like.

### On Windows

1. Start Docker Desktop.
2. Unzip the bundle anywhere, for example in Downloads.
3. Double-click **`install.cmd`**. It checks Docker, checks and loads the image, then asks:
   - **your media folder** as a network path, holding `Movies`, `TV` and `Music`, for example `//nas/share/Media`. Type your own;
   - the port (6262), your time zone, and the folder your download client saves finished downloads to, if it's on this PC;
   - the share's user name and password, the same ones File Explorer uses. The password is kept only in a Docker volume, never in a file.
4. It starts StayArrwhile and opens `http://localhost:6262` once it's healthy.

The bundle's own `README.md` has the details: where things live, connecting qBittorrent and Plex, and what to do if the share won't mount.

### On any Docker host

```sh
unzip stayarrwhile-v0.4.2-windows-amd64.zip -d stayarrwhile
cd stayarrwhile
docker load -i stayarrwhile-v0.4.2-windows-amd64.tar.gz      # gives the image stayarrwhile:v0.4.2
```

The bundle's `docker-compose.yml` takes its settings from a `.env` file beside it, and your media from a Docker volume called `stayarrwhile-media`. Make both, then start it:

```sh
mkdir -p backups
cat > .env <<'EOF'
STAYARR_IMAGE=stayarrwhile:v0.4.2
STAYARR_BACKUPS_DIR=./backups
TZ=Europe/London
# optional: a downloads folder outside your media folder
# STAYARR_DOWNLOADS_DIR=/srv/downloads
EOF

# your library, at /media inside the container (change /srv/media to yours)
docker volume create --driver local --opt type=none --opt o=bind --opt device=/srv/media stayarrwhile-media

docker compose -p stayarrwhile --env-file .env up -d
```

- StayArrwhile runs as user `1000`. It must be able to write your library folders and `./backups`: `sudo chown 1000:1000 backups` if your user isn't 1000.
- `docker ps` shows it `healthy` after about 30 seconds. Then open `http://<your-host>:6262`.

### First run

A new install opens **setup**: your owner account, your media servers (Plex, Jellyfin), download clients, bringing your \*arr library over (read-only), and paths and naming. Every step after the first can be skipped and done later in Settings. You'll want a free TMDB API key from themoviedb.org for films and series.

<br>

## Upgrade

Your settings, library and history stay as they are. If a new version changes the database, StayArrwhile takes a "Before update" backup first.

- **Windows:** unzip the new bundle and double-click its `install.cmd`. It sees the old install, asks nothing, loads the new image and restarts. To change the share, port, time zone or downloads folder later, run `install.cmd -Reconfigure`.
- **Docker host:** `docker load` the new image, copy the new `docker-compose.yml` over the old one, set `STAYARR_IMAGE` in `.env` to the new version, then `docker compose -p stayarrwhile --env-file .env up -d`.

## Forgot the owner password?

There's no reset on the web page, on purpose. Run this on the machine itself:

```sh
docker exec -it stayarrwhile stayarrwhile reset-owner
```

It prints a new password once. Sign in with it, then choose your own under Account. Household members who forget theirs ask the owner, who resets them in Settings · People.

<br>

## Check a download

Each release has a `SHA256SUMS` file covering the zip, the security report, the SBOMs and the image digest, and a signature for it (`.sigstore.json`), made with the key in this repo: [`cosign.pub`](cosign.pub). The signing is offline, so there's no public log to check against; `--insecure-ignore-tlog` says just that.

Put the files you downloaded and `cosign.pub` in one folder, then:

```sh
# 1. The checksums file is signed by StayArrwhile's key
cosign verify-blob --key cosign.pub \
  --bundle stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt.sigstore.json \
  --insecure-ignore-tlog=true \
  stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt

# 2. Your files match it (--ignore-missing skips files you didn't download)
sha256sum -c --ignore-missing stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt
```

You want `Verified OK`, then `OK` beside each file. On Windows, Git Bash has `sha256sum`; or compare `Get-FileHash .\stayarrwhile-v0.4.2-windows-amd64.zip` with the zip's line in the file. The Windows installer also checks the image file inside the zip before loading it.

<br>

## Found a bug?

[Open an issue](../../issues/new/choose) with the **Bug report** form. Ideas are welcome too, with the **Idea** form.

The most useful things to include:
- the version (System · About) and how you installed it;
- what you did, what you expected, and what happened;
- the lines from **System · Health** that aren't ● OK;
- a log excerpt from around the time: `docker logs stayarrwhile --since 30m`.

> [!IMPORTANT]
> **Tidy your logs and screenshots first.** StayArrwhile already hides API keys and passwords in its logs, but your **IP addresses, host names, folder paths, user names and email addresses** are yours to remove. Replace them with something like `192.168.x.x`, `/media/…` or `me`. Only the people invited to this repo can see issues, but please share no more than the bug needs.

Security problems are different: please don't open an issue. See [SECURITY.md](SECURITY.md).

<br>

## Your harbour, your rules

No telemetry. Nothing about your library leaves your machine, except calls to the services you connect yourself: TMDB, MusicBrainz and the Cover Art Archive, your indexers, download clients, media servers, OpenSubtitles and your notification channels. A brand-new install contacts nothing at all; every release is tested for that.

<br>

<sub>StayArrwhile uses the TMDB API but is not endorsed or certified by TMDB. Credits and licences of everything the bundle ships: [THIRD-PARTY.md](THIRD-PARTY.md).</sub>
