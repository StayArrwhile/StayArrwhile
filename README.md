<p align="center">
  <img src="docs/assets/hero.png" width="80%" alt="StayArrwhile: a line-drawn sofa on a teal wave above the name in lowercase serif letters, with arr in brass italic and the i drawn as an anchor. Drop anchor. Stay a while.">
</p>

<p align="center"><b>The whole *arr fleet in one ship.</b> Films, series and music: found, fetched, subtitled, sorted.</p>

<p align="center">
  <a href="https://hub.docker.com/r/stayarrwhile/stayarrwhile"><img alt="Docker image: the newest version on Docker Hub" src="https://img.shields.io/docker/v/stayarrwhile/stayarrwhile?sort=semver&logo=docker&logoColor=white&label=version&color=6fd6c8&labelColor=111815"></a>
  <a href="https://hub.docker.com/r/stayarrwhile/stayarrwhile"><img alt="Docker Hub pulls: every download of the image, by people and machines alike" src="https://img.shields.io/docker/pulls/stayarrwhile/stayarrwhile?logo=docker&logoColor=white&label=pulls&color=6fd6c8&labelColor=111815"></a>
  <a href="LICENSE"><img alt="Licence: GPL-3.0" src="https://img.shields.io/badge/licence-GPL--3.0-6fd6c8?style=flat&labelColor=111815"></a>
  <a href="PRIVACY.md"><img alt="Telemetry: none. Read the privacy promises." src="https://img.shields.io/badge/telemetry-none-6fd6c8?style=flat&labelColor=111815"></a>
  <a href="#check-a-download"><img alt="Releases: signed. How to check a download." src="https://img.shields.io/badge/releases-signed-6fd6c8?style=flat&labelColor=111815"></a>
</p>

<p align="center">
  <a href="../../actions/workflows/ci.yml"><img alt="Build: the CI workflow on main" src="https://github.com/StayArrwhile/StayArrwhile/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <a href="https://www.bestpractices.dev/projects/17529"><img alt="OpenSSF Best Practices: the project's answers to the passing criteria" src="https://www.bestpractices.dev/projects/17529/badge"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/StayArrwhile/StayArrwhile"><img alt="OpenSSF Scorecard: how the project is run and protected, scored out of 10" src="https://api.scorecard.dev/projects/github.com/StayArrwhile/StayArrwhile/badge"></a>
</p>

<p align="center">
  <a href="#quick-start"><b>Quick start</b></a> ·
  <a href="#built-in-not-bolted-on">Built in</a> ·
  <a href="#install"><b>Install</b></a> ·
  <a href="docs/start-here/README.md"><b>Start here</b></a> ·
  <a href="#build-it-yourself">Build it</a> ·
  <a href="#switching-from-the-arrs">Switching from the *arrs</a> ·
  <a href="#faq">FAQ</a> ·
  <a href="CONTRIBUTING.md">Contribute</a> ·
  <a href="ROADMAP.md">Roadmap</a> ·
  <a href="PRIVACY.md">Privacy</a> ·
  <a href=".github/SECURITY.md">Security</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/showcase/home.webp">
    <img src="docs/assets/hero-reel.webp" width="100%" alt="A short tour of StayArrwhile: Home from its backdrop down to Needs you and the harbour board, Discover with a preview card and a row sliding along, Shōgun from its logo down to season 1 and its episodes, the Films grid, Daft Punk’s albums, Ctrl K finding Dune: Part Two, the VPN guard pausing and resuming downloads, a whole library’s quality profile change, and the app on three phones, each in turn scrolling down, up and down again, then approving a request, opening Breaking Bad’s preview and opening Dune: Part Two’s menu.">
  </picture>
</p>
<p align="center"><sub>A short compilation of some of StayArrwhile's screens and features.</sub></p>

**StayArrwhile runs your whole media library from a single app on your own server.** It finds, grabs, imports, renames, subtitles and organises your films, series and music, and lets the household ask for more. **Play** hands off to Plex or Jellyfin.

<p align="center">
  <b>Films</b> instead of Radarr ·
  <b>Series</b> instead of Sonarr ·
  <b>Music</b> instead of Lidarr ·
  <b>Indexers</b> instead of Prowlarr ·
  <b>Subtitles</b> instead of Bazarr ·
  <b>Requests</b> instead of Seerr
</p>

<br>

## The story behind it

My home library is over 12 TB, and my family (plus a few friends) always have something new to ask for. On the usual \*arr stack, that meant six or seven services, and any one of them could bring the whole lot to a halt. Often.

I wanted one place to run all of it, and most of all, I wanted it to run itself. Every chore that used to need an add-on or a script is built in here, each one set to **Off**, **Ask me** or **Automatic**, and it tells me what it did and why.

These days, my part is mostly approving requests and watching things arrive.

> [!WARNING]
> **Alpha.** It runs every day on a real homelab, but it's young, so [tell us](#found-a-bug) about the rough edges. **Back up first:** it renames and moves files in your library, as Radarr and Sonarr do. Leave your old \*arr apps running for now: the import never writes to them. The code is here, and pull requests are welcome: see [Contributing](#contributing).

<br>

## Quick start

Run it with Docker Compose, on Linux, a NAS, Unraid or Docker Desktop. Pick the compose file for where your media lives, save it as `docker-compose.yml` in a folder of its own, and start it.

> **Back up first:** it renames and moves files in your library, as Radarr and Sonarr do.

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
- **On Windows,** the [installer](#on-windows) can do all of this for you, and keeps the password in Docker instead of a file.

<sub>On Windows, save the files from Notepad as **All files**, so they don't end in `.txt`.</sub>

### Start it

In a terminal, in the folder with `docker-compose.yml`:

```sh
docker compose up -d
```

Then open **`http://localhost:6262`**, or `http://<your-server>:6262` from another machine. The setup wizard asks you to create your owner account, and [First run](#first-run) takes it from there.

### Update

```sh
docker compose pull
docker compose up -d
```

Your settings stay in the `stayarrwhile-config` volume, and StayArrwhile saves a "Before update" backup before any change to its database. To choose when you update, swap `latest` for a release's tag, such as `vX.Y.Z` from the [releases](../../releases).

### Just trying it?

One command, with your media on this machine:

```sh
docker run -d --name stayarrwhile --restart unless-stopped -p 6262:6262 -v stayarrwhile-config:/config -v /path/to/media:/media stayarrwhile/stayarrwhile:latest
```

It uses the same `stayarrwhile-config` volume, so you can move to Compose later and keep everything. To update it: `docker pull stayarrwhile/stayarrwhile:latest`, then `docker rm -f stayarrwhile` and the same command.

Docker Desktop's own **Run** button keeps settings in a volume the next version won't use, so start it with this command instead.

<br>

## Built in, not bolted on

### A download gets stuck. It's rescued, and you're told why.

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/clips/rescue-still.webp">
    <img src="docs/assets/clips/rescue.webp" width="100%" alt="Two cards in Activity's Needs you. The second says Furiosa: A Mad Max Saga (2024) is stuck: no seeders for 5 minutes, your rule is 5 minutes, with Rescue now and Keep waiting. The pointer presses Rescue now, the card goes, and the view moves down to the Autopilot list: Rescued, Furiosa: A Mad Max Saga (2024), no seeders for 5 min, by you, above Asked you for the same download.">
  </picture>
</p>

No seeders, no metadata, or crawling below your speed floor: it's removed, the release is blocked, and a new one is searched for. On **Ask me** it asks first, as here; on **Automatic** it just does it. Private trackers are left alone unless you say so.<br>
<sub>Without it, you'd reach for Cleanuparr, Decluttarr or Swaparr.</sub>

### The VPN drops. Every torrent pauses, then carries on.

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/clips/vpn-still.webp">
    <img src="docs/assets/clips/vpn.webp" width="100%" alt="Activity, At sea: Poor Things downloading at 60%, with Pause all. The VPN drops: the card turns to At sea, paused, and Pause all becomes Resume all. The VPN comes back and the download carries on. The view moves down to the Autopilot list: Resumed, VPN guard, the VPN is back, 37 torrents resumed, above Paused, VPN guard, the VPN is down: qBittorrent's interface wg0 is gone, 37 torrents paused.">
  </picture>
</p>

Nothing carries on over your own connection, and exactly the torrents it paused resume when the VPN is back.<br>
<sub>Without it, you'd bind qBittorrent to the VPN's interface, or use a kill switch.</sub>

### Films already on disk? Added where they are.

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/clips/found-still.webp">
    <img src="docs/assets/clips/found.webp" width="100%" alt="Found on disk: About Time (2013) is a sure match, with Add as About Time (2013), Match to and Ignore. The pointer presses Add, the view moves up to the note Added About Time (2013) from disk with a link, and the pointer follows it to the film's page: In your library, cutoff met.">
  </picture>
</p>

Films, series and music in your folders but in no app are listed with a suggested match. **Add** links the files where they are. Nothing moves unless you ask.

### A whole library on a new profile. With Undo.

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/clips/bulk-still.webp">
    <img src="docs/assets/clips/bulk.webp" width="100%" alt="Films as a table. The pointer presses Select, then Select all 29, then Quality profile. The dialog asks: Move 20 films from HD-1080p to UHD-2160p? and notes 9 already on UHD-2160p. The pointer presses Move 20 films, the Profile column changes to UHD-2160p, and a note offers Undo. The pointer presses Undo and every profile goes back to HD-1080p.">
  </picture>
</p>

Pick titles one by one or all at once, then change their quality profile, monitoring, subtitles or folder together. The confirm says exactly what will change before anything does, and **Undo** stays for five minutes.

### Everything, two keys away.

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/clips/ctrlk-still.webp">
    <img src="docs/assets/clips/ctrlk.webp" width="100%" alt="Ctrl K opens search over Home. With dune typed, it lists Dune and Dune: Part Two in the library, and series from TMDB that aren't, with a preview beside them. The pointer picks Dune: Part Two and its page opens.">
  </picture>
</p>

<kbd>Ctrl</kbd> <kbd>K</kbd> (<kbd>⌘</kbd> <kbd>K</kbd> on a Mac) finds anything in the library, adds what isn't, and goes to any page or setting.

### The whole autopilot

<p align="center">
  <img src="docs/assets/autopilot-jobs.svg" width="100%" alt="The autopilot's six jobs, what each does, and what you'd use without it: the same as the table below.">
</p>

<details>
<summary>The same as a table</summary>

| Job | What it does | Without it |
|---|---|---|
| **Stuck downloads** | No seeders, no metadata or too slow: removed, blocked, searched again. A cap per title. | Cleanuparr, Decluttarr, Swaparr |
| **Held-up imports** | Files still copying, a copy that stalled: tried again a little later each time. | Cleanuparr's force import, or by hand |
| **VPN guard** | Pauses every torrent while the VPN is down, resumes exactly those after. | Interface binding, a kill switch |
| **Left in the download folder** | Lists files no download owns, clears the ones your library already has. | qbit_manage, Cleanuparr |
| **Lower the bar** | After the profile's wait with nothing good, settles one step lower, then upgrades when the wanted release turns up. | A second profile switched by hand, or qBitrr |
| **Save disk space** | As a disk fills: smaller releases of the same quality first, then upgrades pause. | Watching the disk yourself |

</details>

<sub>The VPN guard's three settings are Off, Warn only and Pause automatically.</sub>

**Coming next:** a music inbox that sorts what you drop in, download windows, a weekly report, clean-up by what's been watched, TRaSH Guides sync, following actors and lists, and your own "when this happens, do that" rules. [See the roadmap.](ROADMAP.md)

<br>

## Also aboard

<p align="center">
  <img src="docs/assets/also-aboard.svg" width="100%" alt="Ten more things on board, each in short: the same as the table below.">
</p>

<sub>The privacy promises are in [PRIVACY.md](PRIVACY.md), and the release checks in [SECURITY.md](.github/SECURITY.md).</sub>

<details>
<summary>The same as a table</summary>

| On board | In short |
|---|---|
| **Storm warnings** | Coming up shows the next 7 days, with warnings before trouble arrives: 4K on day one, packs while a season airs, a disk running out, no indexer for a kind of download. Each with a one-click fix. |
| **The harbour board** | Every title takes the same route, **Asked → Searched → Chosen → At sea → Unloaded → Subtitled → Docked**, on one card that looks the same everywhere. |
| **Decisions in plain words** | A manual search shows every release's verdict, and the reasons for each one turned down, written out in full. |
| **Requests for the household** | Discover, one-click asks, **Me too**, approvals, quotas and kids accounts. Members sign in with Plex or Jellyfin. |
| **559 indexer sites** | Newznab, Torznab and Cardigann built in, with health, limits, back-off and FlareSolverr. Served as feeds to other apps too. |
| **Subtitles that line up** | From OpenSubtitles.com, scored, then synced to the audio. Only for languages you don't understand. |
| **Music, track by track** | MusicBrainz and the Cover Art Archive. Anything under 80% sure waits for you, with the tracks side by side. |
| **Backups** | Scheduled, before every upgrade, and off-site to a second folder. |
| **Made for everyone** | Keyboard first, visible focus, 4.5:1 contrast, reduced motion respected, 44 px targets on a phone, and every status with a symbol and a word as well as a colour. |
| **Built to be trusted** | [No telemetry](PRIVACY.md). Every release signed, with a security report, SBOMs and vulnerability, secrets and ZAP scans ([SECURITY.md](.github/SECURITY.md)). |

</details>

<br>

## A look around

<p align="center">
  <img src="docs/assets/showcase/discover.webp" width="100%" alt="Discover: All, Films and Series, then Trending this week and a row of recommendations, each poster with a corner badge that says where it stands: In library, At sea or Not here.">
</p>
<p align="center"><sub><b>Discover.</b> Every poster says where it stands: in the library, at sea, asked for, or not here.</sub></p>

<p align="center">
  <img src="docs/assets/showcase/title.webp" width="100%" alt="Dune: Part Two's page: its logo over the backdrop, In your library with an upgrade wanted, year, certificate, running time and genres, Trailer, the Overview, Releases, Subtitles and History tabs, and Your copy.">
</p>
<p align="center"><sub><b>A title.</b> One page per film or series, with your copy in plain words.</sub></p>

<p align="center">
  <img src="docs/assets/showcase/decision.webp" width="100%" alt="Interactive search for Dune: Part Two: each release with its indexer, size, age, seeders, quality and score, and under each rejected one the reason in words.">
</p>
<p align="center"><sub><b>Why, not just what.</b> Each release's verdict, and its reasons.</sub></p>

<p align="center">
  <img src="docs/assets/showcase/indexers.webp" width="100%" alt="The bridge · Indexers: the Example indexer, healthy, with its answers in the last 24 hours, and the search and FlareSolverr settings beside it.">
</p>
<p align="center"><sub><b>Indexers.</b> Health, limits and back-off for each one.</sub></p>

<p align="center">
  <img src="docs/assets/showcase/phone.webp" width="100%" alt="Three phone screens side by side: Home, Discover and Dune: Part Two's page, each laid out for a 390-pixel-wide screen.">
</p>
<p align="center"><sub><b>On a phone.</b> The same app, laid out for a thumb.</sub></p>

<p align="center"><sub>All pictures are from a showcase instance: well-known titles with their real posters, an invented household, one "Example indexer", fake downloads, paths under <code>/media</code>.</sub></p>

<br>

## Compared with the six-app stack

<p align="center">
  <img src="docs/assets/compare-six-app-stack.svg" width="100%" alt="The six-app stack against StayArrwhile, row by row: the same comparison as the table below.">
</p>

<details>
<summary>The same comparison as a table</summary>

| | The six-app stack | StayArrwhile |
|---|---|---|
| **To install, update and back up** | Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr | One app, one image |
| **Web interfaces** | Six, each with its own search | One, with one search (<kbd>Ctrl</kbd> <kbd>K</kbd>) |
| **Databases** | Six | One SQLite file, in one backup |
| **Wiring the apps together** | Each pair connected by hand, in both directions | Nothing to wire: it's one program |
| **Where a stuck download shows** | In whichever app grabbed it | On Home and in Activity · Needs you, with the fix |
| **Indexers** | Prowlarr, synced out to each app | Built in, and served as feeds to other apps too |
| **Requests** | A separate app | Built in |

</details>

<br>

## Switching from the \*arrs

The import is **read-only**. It copies the library, profiles, indexers and requests out of your Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr, and never writes back, so your current setup carries on untouched while you try StayArrwhile. Retire it whenever you like.

1. Install StayArrwhile (below), with the old apps still running.
2. Point the setup wizard's **Bring your library** step at each app: its address, and the API key from its Settings → General.
3. Look through your library in StayArrwhile. When it all checks out, switch the old apps off.

Already using Decluttarr, Cleanuparr or qbit_manage? Set the matching autopilot job to **Ask me** first and watch what it would do in Activity. Then turn the add-on off, so the two don't both act on the same download.

### Plays well with others

Your phone apps, Recyclarr, Home Assistant and request tools keep working: StayArrwhile speaks their language, with one API key from The bridge · General. **Nothing deletes files through these APIs.**

| Speaks | Address | Checked with |
|---|---|---|
| **Radarr v3** | `http://<host>:6262` or `/radarr` | Recyclarr 8.8.1 syncing TRaSH profiles, custom formats and sizes |
| **Sonarr v3** | `http://<host>:6262/sonarr` (series paths also at `/api/v3`) | The requests LunaSea makes |
| **Prowlarr** | `http://<host>:6262/prowlarr`, per indexer `/prowlarr/<id>/api` | The requests Sonarr, Radarr and Lidarr make |
| **Torznab / Newznab feeds** | `/feeds/torrents`, `/feeds/usenet`, `/feeds/<id>`, `/feeds/all` | The requests Sonarr, Radarr, Lidarr and Prowlarr make |
| **iCal** | `/feeds/calendar.ics?apikey=<key>` | Any calendar app |

<details>
<summary><b>Exactly which endpoints</b></summary>
<br>

- **Radarr v3:** `movie`, `movie/lookup`, `moviefile`, `qualityprofile` (+ `schema`), `qualitydefinition`, `customformat`, `rootfolder`, `tag`, `queue`, `history`, `calendar`, `command`, `system/status`, `config/naming`, `config/mediamanagement`.
- **Sonarr v3:** `series` (+ `lookup`), `episode`, `episodefile`, `calendar`, `queue`, `history`, `wanted/missing`, `command`, `release`, `qualityprofile`, `qualitydefinition` (series sizes), `customformat`, `rootfolder`, `tag`, `config/naming`, `system/status`.
- **Prowlarr:** `indexer`, `search`, `system/status`.
- **Feeds:** the API path is `/api`, with StayArrwhile's API key. Downloads go through StayArrwhile, so your indexers' own keys never leave the box.

</details>

<br>

## Not aboard yet

Honest limits for an alpha. Anything with a version is on [the roadmap](ROADMAP.md).

- **Play anything.** By design: **Play** hands off to Plex or Jellyfin.
- **A weekly autopilot report, or download windows.** v0.4.7.
- **Clean up the library by what's been watched.** v0.5.0.
- **Sync TRaSH Guides by itself.** v0.5.1. Recyclarr works today, through the Radarr v3 API.
- **Import lists, or a Discord bot.** v0.6.0.
- **Books, comics, adult content or IPTV.** Not planned.

<br>

## Steady as she goes

StayArrwhile is meant to be the calm part of your setup, so new versions arrive at a steady pace rather than in bursts.

- **Until v1.0.0:** a release when it's ready, each reviewed, tested and signed before it's shared. An urgent fix (security, your data at risk, downloads broken) goes out as soon as it's fixed.
- **From v1.0.0, two tracks to choose from:**

| Track | For | How often |
|---|---|---|
| **Stable** | Most homes | Every week or two, after a full round of checks |
| **Nightly** | Anyone who wants the newest work early, and to help test it | Every night, from the latest code |

<br>

## Install

About 15 minutes. At the end, StayArrwhile is open in your browser, asking you to create your account. [Start here](docs/start-here/README.md) then takes you to your first film in four more short pages.

> [!IMPORTANT]
> **Back up first:** your library folders, and your \*arr apps' own backups if you're moving in. StayArrwhile renames and moves files, as Radarr and Sonarr do, and it's an alpha.

### Before you start

| | You need | What it's for |
|:-:|---|---|
| ✔ | **Docker** on a 64-bit PC or server | Docker runs StayArrwhile in its own sealed box (a *container*), so it can't clash with anything else. On Windows 10 or 11, install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (free). On Linux, Unraid or a NAS, use Docker with Compose. |
| ✔ | **About 1 GB of free disk** | For StayArrwhile itself. Your films stay where they are. |
| ✔ | **A download client:** qBittorrent or SABnzbd | The program that does the downloading. qBittorrent for torrents, SABnzbd for Usenet. |
| ✔ | **A free TMDB API key** | TMDB is the film and TV database behind the posters, titles and descriptions. [Get a key](https://www.themoviedb.org/settings/api) with a free account. |
| ○ | **Plex or Jellyfin** | To watch things. **Play** opens titles there. |
| ○ | **Indexer accounts** | Indexers are the sites that list what's available. 559 are built in; public ones work straight away, private ones need your login. |
| ○ | **Your \*arr apps' API keys** | Only to move your library across. They're only read. |

<sub>Also handy: [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) for indexer sites behind a "checking your browser" page, an OpenSubtitles.com account for subtitles, and a VPN on your download client for the VPN guard.</sub>

### On Windows

1. **Start Docker Desktop**, and wait until it says the engine is running.
2. **Download** `stayarrwhile-v0.4.5-windows-amd64.zip` from the [latest release](../../releases) (under **Assets**). You can [check it](#check-a-download) first. It's small: the installer downloads StayArrwhile itself. **No internet on this PC?** Take `stayarrwhile-v0.4.5-windows-amd64-offline.zip` instead (73 MB): it carries StayArrwhile inside, and downloads nothing.
3. **Unzip it:** right-click the zip, choose **Extract All…**, then **Extract**.
4. **Double-click `install.cmd`** in the new folder. It checks Docker, then downloads StayArrwhile from Docker Hub, or GitHub's registry if Docker Hub doesn't answer, by the release's exact digest, so Docker checks every byte (from the offline zip, it checks the image file and loads it instead). Then it asks:

   | It asks for | Type |
   |---|---|
   | Your media folder | The network path of the folder that holds `Movies`, `TV` and `Music`, for example `//nas/share/Media` |
   | The port | Press <kbd>Enter</kbd> for 6262 |
   | Your time zone | Press <kbd>Enter</kbd> to keep the one it suggests |
   | Your finished downloads folder | The folder qBittorrent saves to, if it's on this PC. Or press <kbd>Enter</kbd> to skip |
   | The share's user name and password | The ones File Explorer uses for that folder. The password is kept in Docker, never in a file |

5. **Wait for "healthy".** Your browser opens **`http://localhost:6262`** by itself.

**You'll see** the setup wizard's welcome page, asking you to create your owner account. That's it: carry on with [First run](#first-run).

### On Linux, a NAS or another Docker host

Copy the zip to your server, and open a terminal in the folder where it is. The zip holds the compose file; Docker downloads StayArrwhile itself from Docker Hub when it starts, for 64-bit x86 or ARM (a Raspberry Pi 4 or 5, say).

1. **Unzip it:**
   ```sh
   unzip stayarrwhile-v0.4.5-windows-amd64.zip -d stayarrwhile
   cd stayarrwhile
   ```
   **No internet on the server?** Unzip `stayarrwhile-v0.4.5-windows-amd64-offline.zip` instead (64-bit x86 only), and load the image it carries: `docker load -i stayarrwhile-v0.4.5-windows-amd64.tar.gz`.
2. **Make its settings file**, `.env`, and a folder for backups. Change `Europe/London` to your time zone:
   ```sh
   mkdir -p backups
   cat > .env <<'EOF'
   STAYARR_IMAGE=stayarrwhile/stayarrwhile:v0.4.5
   STAYARR_BACKUPS_DIR=./backups
   TZ=Europe/London
   EOF
   ```
   With the offline zip, the image you loaded is `stayarrwhile:v0.4.5`: write `STAYARR_IMAGE=stayarrwhile:v0.4.5` instead.
3. **Point it at your media.** Change `/srv/media` to the folder that holds your `Movies`, `TV` and `Music`:
   ```sh
   docker volume create --driver local --opt type=none --opt o=bind --opt device=/srv/media stayarrwhile-media
   ```
4. **Start it.** The first start downloads the image (73 MB), unless you loaded it from the offline zip:
   ```sh
   docker compose -p stayarrwhile --env-file .env up -d
   ```
5. **Check it's healthy.** Run `docker ps`: after about 30 seconds, StayArrwhile's line says `healthy`. Then open **`http://<your-server>:6262`** in a browser.

**You'll see** the setup wizard's welcome page. StayArrwhile runs as user `1000`, so that user needs to be able to write your media folders and `backups` (`sudo chown 1000:1000 backups`).

### First run

The setup wizard takes a few minutes. Only the first step is needed now; you can finish the rest later on **The bridge**, the settings behind the ship's wheel at the top right.

| Step | What you do |
|:-:|---|
| **1 · Welcome** | Create your owner account. |
| **2 · Media server** | Connect Plex or Jellyfin. |
| **3 · Download clients** | Connect qBittorrent or SABnzbd. |
| **4 · Bring your library** | *Optional.* Move in from your Radarr and Sonarr, read-only. |
| **5 · Paths and naming** | Where films, series and music live, and how files are named. |
| **6 · Ready** | You're in. |

Add your TMDB key when it asks. Then press <kbd>Ctrl</kbd> <kbd>K</kbd>, type a film's title and press **Add**. [Start here](docs/start-here/README.md) walks through each of these, with what to do when something doesn't work.

### If a step doesn't work

| If you see | Try this |
|---|---|
| The installer says Docker isn't running | Open Docker Desktop, wait until it says the engine is running, then double-click `install.cmd` again. |
| The installer couldn't download the image | It says why. Check the PC is online (behind a proxy: Docker Desktop's Settings · Resources · Proxies), then double-click `install.cmd` again. Or use the offline zip, which downloads nothing. |
| Nothing at `localhost:6262` | Give it 30 seconds; `docker ps` shows `healthy` when it's ready. If the port is taken, pick another with `install.cmd -Reconfigure` (Windows) or `STAYARR_HOST_PORT` in `.env`. |
| "Docker could not open the share", or "Permission denied" | The share's user name or password is wrong: try them in File Explorer, then run `install.cmd -Reconfigure`. On a Docker host, let user `1000` write the media folders. |

More in [If it doesn't work](#if-it-doesnt-work) below, and on [Start here's install page](docs/start-here/1-install.md).

### Upgrade

Your settings, library and history stay as they are, and before any upgrade that touches the database, StayArrwhile saves a "Before update" backup.

- **Windows:** unzip the new bundle and double-click its `install.cmd`. It sees the old install, asks nothing, gets the new version (downloaded, or from the offline zip) and restarts. To change your answers later, run `install.cmd -Reconfigure`.
- **Docker host:** copy the new `docker-compose.yml` over the old one, set `STAYARR_IMAGE` in `.env` to the new version, such as `stayarrwhile/stayarrwhile:v0.4.5` (from the offline zip, `docker load` its image first and use `stayarrwhile:v0.4.5`), then `docker compose -p stayarrwhile --env-file .env up -d`.

### Forgot the owner password?

There's no reset on the web page, on purpose. Run this on the machine itself:

```sh
docker exec -it stayarrwhile stayarrwhile reset-owner
```

It prints a new password once. Sign in with it, then choose your own under Account. Household members who forget theirs ask the owner, who resets them in The bridge · People.

<br>

## If it doesn't work

**Start with the built-in check:** The bridge · System runs every health check (download clients, root folders and hardlinks, metadata, indexers, subtitles) and puts a fix link beside anything that isn't right. Anything that needs you now is also in Activity · Needs you.

| What you see | Usually because | The fix |
|---|---|---|
| Nothing on port 6262 | The container isn't healthy yet, or the port is taken | `docker ps` shows `healthy` about 30 s after the start. Change the port with `install.cmd -Reconfigure` on Windows, or `STAYARR_HOST_PORT` in `.env` |
| "Permission denied" when importing | StayArrwhile can't write your library | Windows: check the share's user name and password with `install.cmd -Reconfigure`. Docker host: let user `1000` write the library folders |
| Imports copy instead of hardlink, and the disk fills twice | Downloads and the library are on different filesystems | Put both on one filesystem. System says "hardlinks OK" when they're right |
| A download finishes but never imports | The client reports a path StayArrwhile can't see | Add a remote path mapping in The bridge · Connections; the screen suggests one |
| An indexer says it's behind a browser challenge | The site checks for a real browser (Cloudflare) | Run [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr), set its address in Indexers, and tick **Route through FlareSolverr** on that indexer |
| A search finds nothing | Indexers resting after errors, or not asked | The search note names any indexer that didn't answer; Indexers shows each one's health, with **Try now** |
| No posters or no Discover rows | No TMDB key, or a wrong one | The bridge · General · Metadata. The key is checked when you save it |
| Subtitles never arrive | No subtitle provider | Add OpenSubtitles.com in The bridge · Connections |

Still stuck? [Open an issue](#found-a-bug).

<br>

## FAQ

<details>
<summary><b>Must I switch off Radarr and Sonarr before I start?</b></summary>
<br>
No. The import copies from them without changing anything, so they keep working exactly as before. Switch them off once StayArrwhile has earned it. See <a href="#switching-from-the-arrs">Switching from the *arrs</a>.
</details>

<details>
<summary><b>I already run Decluttarr, Cleanuparr or qbit_manage. Do I still need them?</b></summary>
<br>
Probably not for StayArrwhile's own downloads: stuck torrents, leftovers and held-up imports are autopilot jobs. Set each one to <b>Ask me</b> first and watch what it would do in Activity, then turn the add-on off once you trust it. If both run at once, they may both act on the same download.
</details>

<details>
<summary><b>Does it play my films?</b></summary>
<br>
No. It manages media: finds, grabs, imports, renames, subtitles and organises it. <b>Play</b> opens the title in Plex or Jellyfin, and household members sign in with either.
</details>

<details>
<summary><b>Will my phone apps, Recyclarr and request tools still work?</b></summary>
<br>
Yes. StayArrwhile speaks the Radarr v3, Sonarr v3 and Prowlarr APIs and serves Torznab and Newznab feeds. See <a href="#plays-well-with-others">Plays well with others</a>.
</details>

<details>
<summary><b>Does it phone home?</b></summary>
<br>
No. No analytics, telemetry or crash reports. It only talks to the services you configure. The full list is in <a href="PRIVACY.md">PRIVACY.md</a>.
</details>

<details>
<summary><b>Where's my data?</b></summary>
<br>
The database, <code>secret.key</code>, logs and the artwork cache are in the Docker volume <code>stayarrwhile-config</code>. Backups run daily into the backups folder you chose at install, and can also go to a second folder, such as a NAS share. Backups hold <code>secret.key</code>, so a restore on a new machine still opens your saved keys and passwords: keep downloaded backups private.
</details>

<details>
<summary><b>How big is it?</b></summary>
<br>
A 73.4 MB download (the v0.4.5 image, compressed), 267 MB unpacked with ffmpeg, ffprobe and alass inside, and about 18 MiB of memory at rest. Measured on 7 Dec 2026 on GitHub's runner (linux/amd64); your library's size changes the memory figure.
</details>

<details>
<summary><b>Can I build it myself?</b></summary>
<br>
Yes. The code is here: see <a href="#build-it-yourself">Build it yourself</a>.
</details>

<br>

## Check a download

Each release has a `SHA256SUMS` file covering both zips, the security report, the SBOMs and the image digest, and a signature for it (`.sigstore.json`), made with the key in this repo: [`cosign.pub`](deploy/cosign.pub). The signing is offline, so there's no public log to check against; `--insecure-ignore-tlog` says just that.

Put the files you downloaded and `cosign.pub` in one folder, then:

```sh
# 1. The checksums file is signed by StayArrwhile's key
cosign verify-blob --key cosign.pub \
  --bundle stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt.sigstore.json \
  --insecure-ignore-tlog=true \
  stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt

# 2. Your files match it (--ignore-missing skips files you didn't download)
sha256sum -c --ignore-missing stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt
```

You want `Verified OK`, then `OK` beside each file. On Windows, Git Bash has `sha256sum`; or compare `Get-FileHash .\stayarrwhile-v0.4.5-windows-amd64.zip` with the zip's line in the file. The Windows installer also checks the image: one it downloads against the release's exact digest, and the offline zip's image file against its checksum before loading it.

The images on Docker Hub and GitHub's registry are signed too, keyless, by this repository's Images workflow:

```sh
cosign verify docker.io/stayarrwhile/stayarrwhile:v0.4.5 \
  --certificate-identity-regexp '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

<br>

## Build it yourself

You'll need Go 1.26, Node 26 and `make`. Docker, to build the image.

```sh
git clone https://github.com/StayArrwhile/StayArrwhile.git
cd StayArrwhile
make web-deps     # the web app's packages
make build        # the web app, embedded into one binary: bin/stayarrwhile
make docker       # the image, stayarrwhile:<version>
```

`make dev` runs the API with live reload and the web app's dev server (open `http://localhost:5173`); `make seed` fills a dev database with sample data. `make help` lists the rest.

<br>

## Run the tests

```sh
make test         # Go tests, the web app's tests (Vitest), and the tools' tests
make lint         # golangci-lint, eslint, tsc --noEmit, prettier --check
make e2e          # the browser tests (Playwright): every page, axe-core, phone layouts
```

Nothing in the tests touches a real server: download clients, media servers, indexers and the \*arr apps are fakes, and every test runs in its own temporary folder. The release parser and the decision engine are test-first, with a corpus of real release names in `testdata/parser` that only grows.

<br>

## How it's built

One Go program with the web app embedded, one SQLite database, one Docker image.

```mermaid
flowchart LR
  browser["Browser or phone"] --> api["HTTP: /api/v1, Server-Sent Events,<br>Radarr/Sonarr v3, Prowlarr, feeds"]
  subgraph one["One Go process"]
    api --> services["Films · Series · Music · Indexers · Decisions<br>Downloads · Import · Subtitles · Requests · Autopilot"]
    services --> jobs["Jobs and schedules"]
    services --> events["Events"]
    services --> db[("SQLite (WAL)")]
    jobs --> db
  end
  services --> out["TMDB · MusicBrainz · indexers · qBittorrent / SABnzbd<br>Plex / Jellyfin · OpenSubtitles"]
```

Anything that takes longer than a request becomes a job; anything that changes state publishes an event, which reaches the browser over Server-Sent Events. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) has the whole picture: the stack, the folders, the data model, jobs, events and the API. [docs/DECISION-ENGINE.md](docs/DECISION-ENGINE.md) explains how releases are parsed, scored and chosen.

<br>

## The API

Everything the web app does goes through the same REST API, under `/api/v1`, described in [`internal/api/openapi.yaml`](internal/api/openapi.yaml), the source of truth that the server's types and the web app's client are generated from. Scripts use the API key from The bridge · General, in the `X-Api-Key` header; it acts as an admin, never as the owner. Errors come back in plain words, with a hint at the fix. Live updates come from `/api/v1/events` as Server-Sent Events. The compatible APIs (Radarr v3, Sonarr v3, Prowlarr, Torznab and Newznab) are under [Plays well with others](#plays-well-with-others).

<br>

## Contributing

Bug reports, ideas and pull requests are all welcome. For anything bigger than a fix, open an issue first so we can agree on the shape before you build it. [CONTRIBUTING.md](CONTRIBUTING.md) has the details: how to set up, the commit standard (`area: what changed`), what a pull request needs to pass, and the design and accessibility rules every screen follows.

<br>

## Licence

StayArrwhile is free software under the [GNU General Public License v3.0 or later](LICENSE), the same licence as Radarr, Sonarr, Lidarr, Prowlarr and Bazarr. Everything the release bundle ships, with its licence, is in [THIRD-PARTY.md](docs/THIRD-PARTY.md).

<br>

## Found a bug?

[Open an issue](../../issues/new/choose) with the **Bug report** form. Ideas are welcome too, with the **Idea** form.

The most useful things to include:
- the version (System · About) and how you installed it;
- what you did, what you expected, and what happened;
- the lines from **System · Health** that aren't ● OK;
- a log excerpt from around the time: `docker logs stayarrwhile --since 30m`.

> [!IMPORTANT]
> **Tidy your logs and screenshots first.** StayArrwhile already hides API keys and passwords in its logs, but your **IP addresses, host names, folder paths, user names and email addresses** are yours to remove. Replace them with something like `192.168.x.x`, `/media/…` or `me`.

Security problems are different: please don't open an issue. [SECURITY.md](.github/SECURITY.md) says how to report one privately, and what happens next.

<br>

<p align="center">
  <img src="docs/assets/hero.png" width="360" alt="StayArrwhile. Drop anchor. Stay a while.">
  <br>
  <sub>StayArrwhile is <a href="LICENSE">GPL-3.0-or-later</a>. Credits and licences of everything the bundle ships: <a href="docs/THIRD-PARTY.md">THIRD-PARTY.md</a>.</sub>
  <br>
  <sub>Claude was used to assist in the development process, as an observer and check agent.</sub>
  <br>
  <sub>This product uses the TMDB API but is not endorsed or certified by TMDB. Film and series artwork in the pictures above comes from TMDB and belongs to its owners.</sub>
</p>
