# StayArrwhile v0.1.0 (pre-release)

**v0.1.0 is the first pre-release, made for real-world testing on the owner's own setup. It is not 1.0 and not yet stable.** Expect changes, fixes and possibly database migrations between 0.x versions while it is tried against a real library. 1.0 comes after that testing. Every new version takes a backup of the database before it changes anything (see [Upgrading and backups](#upgrading-backups-and-going-back)).

StayArrwhile is one self-hosted program, in one Docker image, that replaces six. It finds, grabs, imports, renames, subtitles and organises films, series and music, and lets the household ask for more. It doesn't play anything: "Play" opens the title in Jellyfin or Plex.

## What replaces what

| You ran | In StayArrwhile | What it does |
|---|---|---|
| **Radarr** | Films | TMDB metadata, quality profiles and custom formats (TRaSH JSON imports), delay profiles, blocklist, manual search that explains every rejection, hardlink-or-copy import, rename, recycle bin, upgrades to the cutoff |
| **Sonarr** | Series | Seasons and episodes, daily and anime numbering, scene mappings, season packs (or episodes now, the pack later), the Forecast with the air time in your zone |
| **Lidarr** | Music | MusicBrainz artists and albums (one request a second, cached), Cover Art Archive covers, editions, track-by-track matching on import; tags are never rewritten |
| **Prowlarr** | Indexers | Newznab, Torznab and 558 bundled Cardigann definitions, FlareSolverr, health with back-off, query and grab limits, and Torznab/Newznab feeds of its own for other apps |
| **Bazarr** | Subtitles | Language profiles, OpenSubtitles.com, embedded-track detection with ffprobe, sync to the audio with alass, quotas shown on System |
| **Seerr** (Overseerr/Jellyseerr) | Requests and users | Sign-in with a local account, Jellyfin or Plex; roles, quotas, kids' age limits, approve/decline, "Me too", Plex watchlist → requests, notifications (Discord, ntfy, email, webhook) |

New, and in one place: **Overview** (the library-pressure barometer, live gauges, what needs you), the **Forecast** with storm warnings and their one-click fixes (4K unlikely on day one, a pack that won't exist for weeks, the disk running out, no indexer for a lane, a film waiting on an estimated release date), **System** (health with fix links, live jobs, CPU/memory/database/queue dials, backups with restore, logs), a phone layout and an installable app.

### Other apps keep working

| App | Point it at | Speaks |
|---|---|---|
| Recyclarr, Home Assistant, Radarr-style clients | `http://<host>:6262` or `/radarr` | Radarr v3 (movies, profiles, formats, quality sizes, queue, history, calendar, commands) |
| LunaSea, nzb360, Sonarr-style clients | `http://<host>:6262/sonarr` | Sonarr v3 (series, episodes, files, calendar, queue, history, wanted, release, commands) |
| Apps that read Prowlarr | `http://<host>:6262/prowlarr` | Prowlarr v1 (indexer, search, status) and per-indexer feeds |
| Anything that takes an indexer | `/feeds/torrents`, `/feeds/usenet`, `/feeds/all`, `/feeds/<id>` | Torznab/Newznab |
| Calendars | `/feeds/calendar.ics?apikey=…` | iCal |

All of them use StayArrwhile's API key (Settings · General).

## Moving over from the *arr apps

The importer reads your old apps and **never writes to them or touches their files**. It only sends GET requests (through a transport that refuses anything else), at most 20 a second per app, and links your existing files in place: nothing is moved, renamed or copied. Because this is a pre-release, keep the old apps running alongside it while you test.

1. **Install** StayArrwhile ([install.md](install.md)) with `/media` mounted so it sees your library at a path it can map (the import asks where each old root folder is, as StayArrwhile sees it).
2. In **first-run setup, step 4 "Bring your library"** (or later at `/import`), enter where your apps run: a host, and an address and API key for each of Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr you have. Apps you don't have are simply "not found".
3. **Scan and plan a dry run.** You see what comes over (films, series, artists, files found on disk, profiles, custom formats, indexers, clients, users, requests) and the conflicts to decide: two apps with a same-named but different profile (merge or keep separate), files the old app lists that aren't on disk, profiles with no equivalent. Nothing is written yet.
4. **Import.** It runs as a job you can watch. If it stops (a restart, a crash), it resumes where it was and never duplicates anything. A report (also as JSON) lists everything that came over, what was skipped and why.
5. **After the import** a metadata refresh fetches artwork and dates from TMDB and MusicBrainz (add your TMDB key first).
6. **Check, then switch.** Keep the old apps running until you're happy. Then point your download clients' categories at StayArrwhile's (`stayarr-films`, `stayarr-tv`, `stayarr-music`), move the apps that talked to Radarr, Sonarr or Prowlarr to the addresses above, and stop the old apps.

Details:

- **Prowlarr hides indexer keys.** Those indexers come over as feeds through Prowlarr, which keep working while Prowlarr runs. To drop Prowlarr, re-enter each indexer's key in Indexers.
- **Download clients with hidden passwords** come over switched off; enter the password under Settings · Connections.
- **Seerr's users** come over with their roles, quotas and requests; they sign in with Jellyfin or Plex as before, or get a local password from the owner.
- **Bazarr's language profiles** become subtitle profiles; **Lidarr's** metadata profiles become metadata profiles.

The owner's own stack was imported this way during development (582 films, 41 series, 1,563 episode files, 437 requests, 0 writes to the old apps).

## Upgrading, backups and going back

- Every start of a new version first takes a **Before update** backup, then migrates the database. This matters more in 0.x, where new versions may change the database. Daily backups at 03:00 keep 14. Restore is one button (owner only), and a safety backup is taken first. See [upgrade-and-backup.md](upgrade-and-backup.md).
- The version is `v0.1.0` in the `version` command, on System · About and in the image labels (`org.opencontainers.image.version`). A build made after the tag reports `git describe` (for example `v0.1.0-3-g1a2b3c4`).
- The **update check** is opt-in: off by default, with no releases address, and it makes no network call until you turn it on and give one. StayArrwhile never updates itself.

## Requirements

- Docker on `linux/amd64` or `linux/arm64`. The image is about 65 MB to download (amd64: 166 MiB of files, arm64: 145 MiB; ffmpeg and alass included). About 25 MB of memory at start, under 150 MB with a 10,000-title library.
- Your own TMDB API key (free). Optional: indexers, qBittorrent or SABnzbd, Jellyfin and/or Plex, an OpenSubtitles.com account.

## Known limits in v0.1.0

- Download clients: qBittorrent and SABnzbd (NZBGet and Transmission are not in this release). Media servers: Jellyfin and Plex (Emby is a basic connector).
- Web push isn't built; a per-user ntfy topic covers phone notifications.
- There is no anonymous browsing on the local network: everyone signs in (viewer mode, kids' limits and requests need to know who is browsing).
- Plex has no API for messaging a person, so "tell me on Plex" relies on Plex's own new-content notice after the import's library refresh.
- Design differences from the reference screens, with reasons, are in [DESIGN-DEVIATIONS.md](DESIGN-DEVIATIONS.md).

## How it was tested, and what wasn't

Two checks were run as substitutes, which the owner accepted:

- **arm64 was tested under emulation, not on a Raspberry Pi.** The linux/arm64 image ran under QEMU in Docker Desktop with a 2,000-film library and the whole browser test suite (30 passed, 4 skipped, the same as amd64). That proves the image, the binary and ffmpeg/alass work on arm64. It says nothing about a Pi's real speed, or how it behaves on an SD card or USB disk.
- **Long-running stability was checked with an accelerated soak, not a real 7-day run.** Every schedule ran for 10 simulated days on a fake clock (about 7 days of schedules in 21 minutes): goroutines stayed flat, and memory levelled off at about 15 MB once the in-memory log was full. Effects that need real time weren't covered: garbage collection and memory fragmentation over days, database WAL and checkpoint growth, log-file rotation, and timer drift. Your real-world use is the first long run.

## For people building from source

- Three commits in the middle of phase 8 (`d65c364`, `cda30d3`, `70876de`) don't build the web bundle: a page was deleted one commit before the router stopped importing it. Every other commit, and the tag, builds. History was left as it is.
- In phase 9, the commits from `d6f982c` to `d6f7704` have stale generated TypeScript types (two optional status fields), so `make gen-check` fails on them; they build and run.
- `make ci` runs the whole pipeline locally in Docker: generated-code check, lint, Go tests with the race detector, the parser fuzz, the 10k-library budgets, two simulated days of schedules, Vitest, the build, Playwright with axe-core on every route, and Storybook.

Licence: GPL-3.0-or-later.
