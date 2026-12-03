<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="assets/hero-light.png">
    <img src="assets/hero.png" width="100%" alt="StayArrwhile: a line-drawn sofa on a teal wave above the name in lowercase serif letters, with arr in brass italic and the i drawn as an anchor. Drop anchor. Stay a while.">
  </picture>
</p>

<p align="center"><b>One app instead of six.</b> Films, series and music: found, fetched, subtitled, sorted.</p>

<p align="center">
  <img alt="Version v0.4.3, pre-release" src="https://img.shields.io/badge/v0.4.3-pre--release-e8b04b?style=flat&labelColor=111815">
</p>

<p align="center">
  <a href="#a-look-around">A look around</a> ·
  <a href="#what-comes-aboard">Features</a> ·
  <a href="#your-harbour-your-rules">Privacy</a> ·
  <a href="#-the-course-ahead">Roadmap</a> ·
  <a href="#before-you-start">Before you start</a> ·
  <a href="#install"><b>Install</b></a> ·
  <a href="docs/start-here/README.md"><b>Start here</b></a> ·
  <a href="#if-it-doesnt-work">If it doesn't work</a> ·
  <a href="#found-a-bug">Found a bug?</a> ·
  <a href="SECURITY.md">Security</a>
</p>

<br>

**StayArrwhile is the whole \*arr stack in one self-hosted app.** It does the work of Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Overseerr/Jellyseerr: it finds, grabs, imports, renames, subtitles and organises your films, series and music, and lets the household browse and ask for more. One program with the interface built in, one Docker image, one database, one set of settings and one place to look when something needs you.

It manages media; it doesn't play it. **Play** hands off to Plex or Jellyfin.

> [!WARNING]
> **This is a pre-release alpha, for friends.** It runs every day on one homelab, and now on yours. Expect rough edges and the odd bug, and tell me about them: that's what this repo is for.
> - Keep your old \*arr apps until you're happy. StayArrwhile's import reads from them and never writes to them.
> - It renames and moves files into your library folders, the way Radarr and Sonarr do. Back up anything you can't replace.
> - Releases land here, each with a short list of what's added and fixed. There's no source code in this repo yet; it comes with the public beta.

<br>

## By the numbers

| | Measured | How |
|---|---|---|
| **Download** | **69.3 MB** | The v0.4.3 image, compressed (`docker image ls`, linux/amd64) |
| **On disk** | 254 MB | The same image unpacked, with ffmpeg, ffprobe and alass inside |
| **Memory at rest** | **24 MiB** | A fresh v0.4.3 container, idle for two minutes (`docker stats`, three readings) |
| **Indexer sites built in** | 559 | 558 Cardigann definitions from Prowlarr/Indexers, plus EXT |
| **Apps, databases, web interfaces** | 1 · 1 · 1 | One program, one SQLite file, one interface |

<sub>Measured on 3 Dec 2026 on a Windows 11 PC with Docker Desktop. Memory at rest moves between runs (23 and 24 MiB in two runs of the same image); the higher is shown. Your library's size changes it too.</sub>

<br>

## A look around

<p align="center">
  <img src="assets/showcase/home.webp" width="100%" alt="Home: the latest arrival's backdrop with Details, a sentence about this week, Needs you with a held-up import and two household requests to approve, and the harbour board with downloads at sea, a delayed one and the ones docked today.">
</p>
<p align="center"><sub><b>Home.</b> What arrived, what needs you, and the harbour board.</sub></p>

<p align="center">
  <img src="assets/showcase/discover.webp" width="100%" alt="Discover: All, Films and Series, then Trending this week and a row of recommendations, each poster with a corner badge that says where it stands: In library, At sea or Not here.">
</p>
<p align="center"><sub><b>Discover.</b> Every poster says where it stands: in the library, at sea, asked for, or not here.</sub></p>

<p align="center">
  <img src="assets/showcase/title.webp" width="100%" alt="Dune: Part Two's page: its logo over the backdrop, In your library with an upgrade wanted, year, certificate, running time and genres, Trailer, the Overview, Releases, Subtitles and History tabs, and Your copy.">
</p>
<p align="center"><sub><b>A title.</b> One page per film or series, with your copy in plain words and the owner's tools as tabs.</sub></p>

<p align="center">
  <img src="assets/showcase/decision.webp" width="100%" alt="Interactive search for Dune: Part Two: each release with its indexer, size, age, seeders, quality and score, and under each rejected one the reason in words.">
</p>
<p align="center"><sub><b>Why, not just what.</b> A manual search shows each release's verdict and its reasons.</sub></p>

<p align="center">
  <img src="assets/showcase/indexers.webp" width="100%" alt="The bridge · Indexers: the Example indexer, healthy, with its answers in the last 24 hours, and the search and FlareSolverr settings beside it.">
</p>
<p align="center"><sub><b>Indexers.</b> Health, limits and back-off for each one, and FlareSolverr in one place.</sub></p>

<p align="center">
  <img src="assets/showcase/phone.webp" width="100%" alt="Three phone screens side by side: Home, Discover and Dune: Part Two's page, each laid out for a 390-pixel-wide screen.">
</p>
<p align="center"><sub><b>On a phone.</b> The same app, laid out for a thumb: five tabs, 44 px targets, and the title pages too.</sub></p>

<p align="center"><sub>From a showcase instance: well-known titles with their real posters, an invented household, one "Example indexer", fake downloads, paths under <code>/media</code>. Retaken for each release.</sub></p>

<br>

## Six apps. One ship.

| Films | Series | Music | Indexers | Subtitles | Requests |
|---|---|---|---|---|---|
| instead of Radarr | instead of Sonarr | instead of Lidarr | instead of Prowlarr | instead of Bazarr | instead of Seerr |

No more six web interfaces, six API keys pasted between them, six databases to back up and six places a download can get stuck. One search finds a film, a series or an album. One Activity page shows everything in flight. One backup holds the lot.

| | The six-app stack | StayArrwhile |
|---|---|---|
| **To install, update and back up** | Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr | One app, one image |
| **Web interfaces** | Six, each with its own search | One, with one search for films, series and albums (<kbd>Ctrl</kbd> <kbd>K</kbd>) |
| **Databases** | Six | One SQLite file, in one backup |
| **API keys pasted between apps** | One per connection, both ways | None: it's one app |
| **Where a stuck download shows** | In whichever app grabbed it | On Home's harbour board and in Activity · Needs you, with the fix |
| **Indexers** | Prowlarr, synced out to each app | Built in, 559 sites, and served as feeds to other apps too |
| **Requests** | A separate app | Built in: Discover, **Me too**, approvals, quotas, kids accounts |
| **Moving across** | — | Reads your six apps and brings everything over, writing nothing to them |

<br>

## The voyage

<p align="center"><b>Asked → Searched → Chosen → At sea → Unloaded → Subtitled → Docked</b></p>

Every film, episode and album takes the same route, and your Home's **harbour board** shows where each one is: **○ Waiting**, **◐ At sea**, **◐ Unloading**, **▲ Delayed** or **● Docked**, on one card that looks the same on Home, in Activity, in Requests and on the title's own page. In the app, every status has a symbol and a word as well as a colour.

<br>

## What comes aboard

<p align="center"><sub>Keyboard first (<kbd>Ctrl</kbd> <kbd>K</kbd> / <kbd>⌘</kbd> <kbd>K</kbd> goes anywhere) · real buttons and labels · visible focus · 4.5:1 contrast · respects reduced motion · works on a phone</sub></p>

<table>
<tr>
<td width="50%" valign="top">

### A cinematic Home
Something to watch comes first: the latest arrival, with Play. **Needs you** sits straight under it, with each fix right there, then the harbour board and what is due tonight and this week. The accent takes its colour from the newest poster, always kept readable at 4.5:1.

</td>
<td width="50%" valign="top">

### Coming up
The next 7 days of films, episodes and albums, with **storm warnings** before trouble arrives: 4K on day one, packs while a season airs, a disk running out, no indexer for a lane. Each comes with a one-click fix, plus snooze and an iCal feed.

</td>
</tr>
<tr>
<td valign="top">

### Discover, for the household
Trending, popular, coming soon, on TV this week and genre rows, all from TMDB. Ask in one click, **Me too** on someone else's ask. Members sign in with Plex or Jellyfin, see only the pages you give them, and kids accounts keep their certificate limit.

</td>
<td valign="top">

### A decision engine you can read
Quality profiles, custom formats with TRaSH-guide names, a minimum number of seeders, cutoffs and upgrades. Nine default profiles ship ready to use. A manual search shows **why** each release was or wasn't chosen, in plain words.

</td>
</tr>
<tr>
<td valign="top">

### The full indexer manager
Newznab, Torznab and **559 bundled Cardigann definitions** (558 from Prowlarr/Indexers, plus EXT, which StayArrwhile maintains), with FlareSolverr for sites behind a browser challenge. It tracks health and backs off after errors, enforces per-hour limits, draws 24-hour sparklines, and serves feeds to other apps.

</td>
<td valign="top">

### Subtitles that line up
OpenSubtitles.com, scored by hash, release group, source and resolution, then **synced to the audio** with alass. Forced and hearing-impaired subtitles are handled by profile. Tracks already inside the video count, so nothing is fetched twice.

</td>
</tr>
<tr>
<td valign="top">

### Music, matched track by track
Artists from MusicBrainz, covers from the Cover Art Archive, editions by country and format. On import, files are matched to the tracks by number, length and title. Anything under 80% confidence waits for you, with the tracks side by side.

</td>
<td valign="top">

### Moving in is read-only
Point it at your existing Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr: it brings the library, profiles, indexers and requests across **without writing a byte** to the old apps. Run them side by side until you're sure. Films and series already on disk but in no app are listed under **Found on disk**, with a suggested match, and adding them leaves the files where they are. Then pick many titles at once to move them to another profile, with Undo.

</td>
</tr>
<tr>
<td valign="top">

### Looks after itself
Health checks with fix links, live jobs, resource dials and logs. **The autopilot** rescues a stuck torrent, tries a held-up import again and pauses torrents when your VPN drops, each with **Off**, **Ask me** and **Automatic**, and says what it did and why in Activity. **Activity · Needs you** lists only what really needs a person.

</td>
<td valign="top">

### Backups, on site and off
Scheduled backups, restore onto a new machine, and an automatic backup before every upgrade. Copies can also go off-site to a second folder, such as a NAS share. StayArrwhile only ever deletes its own backup files there.

</td>
</tr>
</table>

<details>
<summary><b>More on indexers, subtitles and music</b></summary>
<br>

**Indexers.** The Indexers screen shows each one's health, with back-off after errors and rate limits (429), per-hour query and grab limits, 24-hour sparklines, and Test and Test all. Sites behind a browser challenge go through [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr): set its address under The bridge · Indexers · Indexer settings, then turn it on per indexer. Cardigann definitions come from a bundled snapshot of 558 Prowlarr/Indexers definitions (credited in [THIRD-PARTY.md](THIRD-PARTY.md)), plus StayArrwhile's own for sites neither Prowlarr nor Jackett has (EXT, which needs FlareSolverr), plus any in `/config/definitions` (Indexer settings · Reload definitions). A site with a captcha at sign-in asks for a browser cookie instead.

**Subtitles.** A subtitle profile lists languages in order, whether to fetch forced (foreign-parts) subtitles, how to treat hearing-impaired ones, and the lowest score worth downloading. Each quality profile uses one, and a film or series can choose its own under Edit. Set up [OpenSubtitles.com](https://www.opensubtitles.com) under The bridge · Connections. Searches run after each import, every 6 hours for anything still missing, and from the Film and Series pages. Candidates are scored hash 100 > release group 45 > source 15 + resolution 15 > title 10. Each download is synced to the audio with [alass](https://github.com/kaegi/alass) and saved as `Name.en.srt`, `Name.en.forced.srt` or `Name.en.hi.srt`. If a sync fails, the unsynced file is kept and Activity · Needs you asks what to do.

**Music.** Add an artist from Music · Add artist or <kbd>Ctrl</kbd> <kbd>K</kbd>, and pick:
- a quality profile: Lossless, Lossless 24-bit, MP3 and AAC, or Any music
- a metadata profile: which release types count as albums ("Albums + EPs" by default)
- the albums to monitor

MusicBrainz allows one request a second, so StayArrwhile keeps to that across the whole app, backs off when told to, and caches answers for 6 hours. A local mirror's address (10 requests a second) and a contact for the User-Agent go in The bridge · General. Files are named `{Artist}/{Album} ({Year})/{track:00} - {Title}`, and their tags are never changed.

</details>

<br>

## Plays well with others

Your phone apps, Recyclarr, Home Assistant and request tools keep working. StayArrwhile speaks their language, with one API key from The bridge · General. **Nothing deletes files through these APIs.**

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

## Your harbour. Your rules.

**StayArrwhile never phones home.** It talks only to the services *you* add (TMDB, your indexers, your download client, your media server), and nothing about your library ever leaves the box.

● **No telemetry:** no analytics, crash reports or "anonymous usage data". Not even a font from Google.<br>
● **Secrets encrypted at rest,** and kept out of logs and exported settings.<br>
● **Signed releases,** each checked for leaks and known vulnerabilities before it ships.

<details>
<summary><b>All the promises, and how you know</b></summary>
<br>

| | Promise | How you know |
|:-:|---|---|
| ● Today | **Zero telemetry** | Every outside connection is to a service you configured. The full list is in [PRIVACY.md](PRIVACY.md). |
| ● Today | **Secrets locked down** | API keys, passwords and tokens are encrypted at rest, redacted from logs and from exported settings, and never written in plain text. |
| ● Today | **A good neighbour** | MusicBrainz, indexers and every outside service are rate-limited and backed off politely. Your accounts won't get banned for hammering. |
| ● Today | **Moving in touches nothing** | Importing from your *arr apps is strictly read-only: not a single write to the old stack. |
| ● Today | **Checked at every release** | Security linting, race detection and a secret scan run on every release, and nothing ships if they fail. |
| ● Today | **Verified, not promised** | Every release runs StayArrwhile with the network locked down and captures every packet: a new install sends nothing at all, and once set up it reaches only what you configured. Anything else fails the release. |
| ● Today | **Zero known vulnerabilities** | Code, dependencies and the Docker image are scanned for known vulnerabilities on every release, and a finding stops it. The report comes with each release, beside the Windows bundle and inside it. |
| ● Today | **Signed and listed** | Every release comes with a checksum file signed with the project's own key ([`cosign.pub`](cosign.pub)) and a full bill of materials (SBOM). You can see exactly what's inside and [prove it's ours](#check-a-download). |
| ○ Planned | **See it for yourself** *(by v0.7.0)* | An in-app **Outbound connections** page lists every outside host StayArrwhile contacted in the last 24 hours. Don't trust us: watch it. |
| ○ Planned | **Open source** *(the public beta, around v0.7)* | Read every line. GPL-3.0. |

</details>

Found a security problem? Please tell me privately, not in an issue: see [SECURITY.md](SECURITY.md).

<br>

## ⛵ The course ahead

Where StayArrwhile has been, and where it's sailing next. Every automation on the way gets **Off / Ask me / Automatic**, and the manual way always stays.

<p align="center">
  <sub>✅ <b>Docked</b>: released &nbsp;·&nbsp; 🔨 <b>In the yard</b>: being built &nbsp;·&nbsp; ⚓ <b>Next to sail</b>: queued &nbsp;·&nbsp; 🌊 <b>On the horizon</b>: planned</sub>
</p>

### Shakedown cruise: the pre-releases

| | Version | What came aboard |
|:-:|---|---|
| ✅ | **v0.1.x** | Films, series and music end to end, the *arr import, subtitles, the Forecast and backups |
| ✅ | **v0.2.0** | Discover and requesting, plus the Popcorn Galleon |
| ✅ | **v0.2.1** | Minimum seeders, nine default profiles, page access per person |
| ✅ | **v0.2.2** | The cinematic Overview with the harbour board, and off-site backups |
| ✅ | **v0.2.3** | Hardening: fixes for things that could undo each other, a stress run, one-command releases |
| ✅ | **v0.2.4** | The phone pass: layouts at every size, new tab icons, a Filters sheet |
| ✅ | **v0.2.5** | Search reliability: single episodes when a pack won't do, no indexer benched after one hiccup |
| ✅ | **v0.2.6** | Cream Play beside brass Add, tidy phone tiles, an icon for every section |

### A new look

| | Version | What came aboard |
|:-:|---|---|
| ✅ | **v0.3.0** | A top bar with The bridge, one motion system, everyone lands on Home, Discover and the library as rows with preview cards |
| ✅ | **v0.3.1** | Gentler subtitle syncing, qBittorrent "409", indexers that rest for hours, no test files in a NAS bin, and an EXT (ext.to) definition |
| ✅ | **v0.3.2** | Film and series pages with cast, your copy's file details and a clear season picker, plus "Add with…" and Collections |
| ✅ | **v0.3.3** | One card for anything in flight, the owner's Home with Needs you second, Activity and Requests, the admin pages laid out for clarity, and an Add indexer picker you can search |

### Autopilot: hands off, by choice

| | Version | What's coming aboard |
|:-:|---|---|
| ✅ | **v0.4.0** | Stalled-download rescue, a self-healing "Needs you", a VPN guard, and **security checks on every release** from here on. Plus faster releases, steadier searches through FlareSolverr, subtitle fixes, search on a phone's Discover, the top bar clear of an iPhone's status bar and whole at laptop widths, and posters kept on held-up imports |
| ✅ | **v0.4.1** | Fixes from the first days on v0.4.0, select many titles and change them together, files found on disk, a calmer sign-in page and settings, and a new look: the anchored sofa |
| ✅ | **v0.4.2** | The first build for friends: generic install defaults, and a privacy check on every release so the bundle never names anyone's own setup. Plus two small fixes: the banner's slides, and indexer rests |
| ✅ | **v0.4.3** | A full code review, with every bug it found fixed, security and lost files first. Plus **Lower the bar** when nothing good turns up for a while, **Save disk space** as disks fill, one set of poster badges, subtitles only for what you can't understand, moving titles between folders, music on Found on disk, a calmer weekly digest, and getting-started guides |
| ⚓ | **v0.4.4** | A weekly autopilot report, download windows, the installer asking for a memory limit, and artists added back keeping the albums already in their folder |
| 🌊 | **v0.5.0** | Library clean-up rules: Leaving soon, based on watch history |
| 🌊 | **v0.5.1** | TRaSH Guides sync, indexers that look after themselves |
| 🌊 | **v0.6.0** | Import lists and automation profiles (follow an actor, or "rated 8 and up"), smarter auto-approve, **a native Discord bot** |
| 🌊 | **v0.6.1** | Collections and finishing franchises |
| 🌊 | **v0.6.2** | StayArrwhile in your language (English and Hungarian first, then most of Europe), and downloads in it: your language's audio, or its subtitles when there's no dub |
| 🌊 | **v0.7.0** | "When this happens, do that" rules. **The public beta, with the code open,** around the new year |

### Open waters

| | Version | What's coming aboard |
|:-:|---|---|
| 🌊 | **v1.0.0** | The stable release |

<sub>Each release ticks its row here when it's shared.</sub>

<br>

## What it doesn't do yet

Honest limits for a pre-release. Anything with a version is on [the roadmap](#-the-course-ahead).

- **Play anything.** By design: **Play** hands off to Plex or Jellyfin.
- **A weekly autopilot report, or download windows.** v0.4.4.
- **Clean up the library by what's been watched.** v0.5.0.
- **Sync TRaSH Guides by itself.** v0.5.1. Recyclarr works today, through the Radarr v3 API.
- **Import lists, or a Discord bot.** v0.6.0.
- **Run on ARM** (a Raspberry Pi, say). The release bundle is 64-bit x86 only for now.
- **A published image.** Use the release bundle, on Windows or any Docker host, until the release channels at v0.7.0.
- **Books, comics, adult content or IPTV.** Not planned.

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

## Before you start

**You'll need:**

| | What | Notes |
|---|---|---|
| ✔ | **Docker** | Windows 10 or 11: [Docker Desktop](https://www.docker.com/products/docker-desktop/) (uses WSL 2; the installer will offer it). Linux, Unraid or a NAS: Docker with Compose. |
| ✔ | **About 1 GB of free disk** | For StayArrwhile itself. Your media lives wherever it already lives. |
| ✔ | **A download client** | **qBittorrent** for torrents, or **SABnzbd** for Usenet, reachable from the machine running StayArrwhile. |
| ✔ | **A free TMDB API key** | From [themoviedb.org](https://www.themoviedb.org/settings/api) (a free account). It provides posters, titles and descriptions. |

**Good to have:**

| | What | Why |
|---|---|---|
| ○ | **Plex or Jellyfin** | To watch things. StayArrwhile manages the library, and **Play** hands off to your media server. |
| ○ | **Your media folder's location** | A local folder or a network share (for example `//nas/share/Media`). For a share, you'll need its username and password. |
| ○ | **Your Radarr and Sonarr API keys** | Only if you want to bring your existing library over (Settings → General in each app). They're only read, never changed. |
| ○ | **Indexer accounts** | 559 sites are built in. Public ones work straight away; private trackers need your own login or API key. |
| ○ | **[FlareSolverr](https://github.com/FlareSolverr/FlareSolverr)** | Some indexer sites sit behind a Cloudflare "checking your browser" page. FlareSolverr gets past it, and StayArrwhile uses it once it's added under The bridge · Indexers. Run it as its own Docker container. |
| ○ | **An OpenSubtitles.com account** | For automatic subtitles (free, with a daily download allowance). |
| ○ | **A VPN on your download client** | StayArrwhile's VPN guard can pause torrents if it drops. |

<br>

## Install

> [!TIP]
> **New to all this? Follow [Start here](docs/start-here/README.md):** five short pages, from installing to your first film in Plex or Jellyfin, each with what to do if something doesn't work.

Download `stayarrwhile-v0.4.3-windows-amd64.zip` from the [latest release](../../releases), and [check it](#check-a-download) if you like.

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
unzip stayarrwhile-v0.4.3-windows-amd64.zip -d stayarrwhile
cd stayarrwhile
docker load -i stayarrwhile-v0.4.3-windows-amd64.tar.gz      # gives the image stayarrwhile:v0.4.3
```

The bundle's `docker-compose.yml` takes its settings from a `.env` file beside it, and your media from a Docker volume called `stayarrwhile-media`. Make both, then start it:

```sh
mkdir -p backups
cat > .env <<'EOF'
STAYARR_IMAGE=stayarrwhile:v0.4.3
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

Open **`http://localhost:6262`** (or your server's address and port). A new install starts the setup wizard by itself:

| Step | What you do |
|:-:|---|
| **1 · Welcome** | Create your owner account: your username and password. |
| **2 · Media server** | Connect **Plex** or **Jellyfin**, where you'll actually watch things. |
| **3 · Download clients** | Connect **qBittorrent** or **SABnzbd**. |
| **4 · Bring your library** | *Optional.* Import from your existing Radarr and Sonarr. It only reads them and never changes them. |
| **5 · Paths and naming** | Where films, series and music live, and how files are named. |
| **6 · Ready** | You're in. |

Every step after the first can be skipped and finished later on **The bridge** (the settings, behind the ship's wheel at the top right). When it asks, add your free **TMDB API key**: it's what fills in the posters, titles and descriptions. Then press <kbd>Ctrl</kbd> <kbd>K</kbd>, type a film's title and press **Add**.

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

It prints a new password once. Sign in with it, then choose your own under Account. Household members who forget theirs ask the owner, who resets them in The bridge · People.

<br>

## If it doesn't work

**Start with the built-in check:** The bridge · System runs every health check (download clients, root folders and hardlinks, metadata, indexers, subtitles) and puts a fix link beside anything that isn't right. Anything that needs you now is also in Activity · Needs you.

| You see | Usually because | Do this |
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
<summary><b>Do I have to give up my *arr apps on day one?</b></summary>
<br>
No. Moving in reads your Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr and brings the library, profiles, indexers and requests across without writing a byte to them. Run both side by side until you're sure.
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
<summary><b>What does it run on?</b></summary>
<br>
Docker on a 64-bit x86 machine: a Windows PC with Docker Desktop through the bundle's installer, or any Linux or NAS Docker host. See <a href="#what-it-runs-on">What it runs on</a>.
</details>

<details>
<summary><b>Where's my data?</b></summary>
<br>
The database, <code>secret.key</code>, logs and the artwork cache are in the Docker volume <code>stayarrwhile-config</code>. Backups run daily into the backups folder you chose at install, and can also go to a second folder, such as a NAS share. Backups hold <code>secret.key</code>, so a restore on a new machine still opens your saved keys and passwords: keep downloaded backups private.
</details>

<br>

## Check a download

Each release has a `SHA256SUMS` file covering the zip, the security report, the SBOMs and the image digest, and a signature for it (`.sigstore.json`), made with the key in this repo: [`cosign.pub`](cosign.pub). The signing is offline, so there's no public log to check against; `--insecure-ignore-tlog` says just that.

Put the files you downloaded and `cosign.pub` in one folder, then:

```sh
# 1. The checksums file is signed by StayArrwhile's key
cosign verify-blob --key cosign.pub \
  --bundle stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt.sigstore.json \
  --insecure-ignore-tlog=true \
  stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt

# 2. Your files match it (--ignore-missing skips files you didn't download)
sha256sum -c --ignore-missing stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt
```

You want `Verified OK`, then `OK` beside each file. On Windows, Git Bash has `sha256sum`; or compare `Get-FileHash .\stayarrwhile-v0.4.3-windows-amd64.zip` with the zip's line in the file. The Windows installer also checks the image file inside the zip before loading it.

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

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/stayarrwhile-lockup-stacked-tagline.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/stayarrwhile-lockup-stacked-tagline-light.png">
    <img src="assets/stayarrwhile-lockup-stacked-tagline.png" width="240" alt="StayArrwhile. Drop anchor. Stay a while.">
  </picture>
  <br>
  <sub>StayArrwhile is GPL-3.0-or-later. Credits and licences of everything the bundle ships: <a href="THIRD-PARTY.md">THIRD-PARTY.md</a>.</sub>
  <br>
  <sub>This product uses the TMDB API but is not endorsed or certified by TMDB. Film and series artwork in the pictures above comes from TMDB and belongs to its owners.</sub>
</p>
