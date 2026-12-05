# Product brief — StayArrwhile

## One line
One self-hosted app that replaces Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr. It looks like a cinema and works like an instrument panel.

## Who it's for
- **The owner (admin):** runs a homelab and wants a single, beautiful, fast tool to manage films, series and music. They want automation that explains itself: why a release was rejected, what will go wrong this week, what needs attention.
- **Household members (viewers):** e.g. Sam, Mia and Theo (kids). They browse what's there, ask for new things, and get told when requests are ready, mostly on a phone. They never see indexers, profiles or logs.

## Decisions already made
| Area | Decision |
|---|---|
| Audience | Single household / homelab. No multi-tenant, no billing, no public hosting. |
| Playback | Not included. "Play" opens the title in Jellyfin or Plex. |
| Media servers | **Jellyfin and Plex are both first-class**: sign-in, library mapping, refresh after import, watchlist sync (Plex) and play hand-off. Emby is optional, as a later or community connector. |
| Download clients | qBittorrent and SABnzbd first; NZBGet and Transmission next. |
| Metadata | TMDB (films and TV), MusicBrainz + Cover Art Archive (music), ffprobe (files). The user supplies their own TMDB API key. |
| Migration | One-click import from existing *arr apps and Seerr, **read-only** against the old apps. |
| Compatibility | Implement the parts of the Sonarr v3, Radarr v3 and Prowlarr v1 APIs that common tools use (Recyclarr, LunaSea/nzb360, Home Assistant, Seerr-style clients), plus Torznab/Newznab feeds for other apps. |
| Stack | Go single binary, SQLite (WAL), React + TS + Vite embedded, one Docker image. |
| Design | D2 · Barometer Cinematic (see DESIGN-SYSTEM.md). Brass "Arr" in the wordmark. |
| Licence note | Porting logic or test corpora from the *arr projects (GPL-3.0) makes StayArrwhile GPL-3.0. That is acceptable for this project; keep the attribution. |

## Scope: what v1 must do
1. **Library:** films, series (seasons and episodes, including daily and anime numbering), music (artists, albums, tracks). Monitoring, root folders, tags.
2. **Discovery and add:** ⌘K search across the library, TMDB and MusicBrainz, with one-step "add and search".
3. **Indexers:**
   - Newznab and Torznab.
   - A Cardigann (YAML definition) engine for sites without an API.
   - FlareSolverr support.
   - Health, stats and rate-limit handling.
   - Torznab/Newznab feeds of its own for other apps.
4. **Decisions:**
   - Release parsing, quality definitions and profiles (ordered, cutoff, upgrades).
   - Custom formats with scores (TRaSH-compatible JSON import).
   - Delay profiles, blocklist.
   - Manual release search that shows every rejection reason.
5. **Downloads:** send to clients, track the queue, handle finished downloads, import by hardlink (or copy/move), rename from templates, and clean up.
6. **Automation:** RSS sync, missing search, upgrade search, metadata refresh, disk scan and backups on a schedule.
7. **Forecast:** a 7-day calendar across series, films and music, with **storm warnings** (predicted problems with one-click fixes).
8. **Subtitles:** wanted languages per profile, providers (OpenSubtitles.com first), auto-sync on import, embedded-track detection.
9. **Requests and users:**
   - Sign-in with a local account, Jellyfin or Plex.
   - Roles, quotas, auto-approve, allowed profiles, and the pages each person can open, with where they land (F7, v0.2.1).
   - Approve/decline flow, Plex watchlist → requests.
   - Discover (F2, v0.2.0): browse trending, popular, upcoming and genre rows from TMDB, each title marked in the library, asked for, or free to ask for, and ask in one click.
10. **Notifications:** Discord, ntfy, email (SMTP), webhook. An event × channel matrix, quiet hours with exceptions, a weekly digest.
11. **System:** health checks, running jobs, backups/restore, logs viewer, about.
12. **Viewer mode and phone:** a simple household view on desktop and a phone layout with bottom tabs (installable PWA).

## Non-goals (v1)
- A media player or transcoding.
- Books/comics (Readarr/Mylar), adult content, IPTV.
- Multi-instance or cluster deployments. One process owns the DB.
- A public SaaS or remote-access relay. Remote access is the owner's reverse proxy.

## Storm vocabulary (product language)
- **Forecast:** the calendar of upcoming releases.
- **Storm warning:** a predicted problem, e.g. "4K unlikely on release day", "season pack won't exist for weeks" or "disk will fill". It always comes with a one-click fix.
- **Needs you:** problems happening now that need a human decision (blocked import, stalled torrent).
- **Library pressure:** the barometer dial on Overview, showing wanted against on disk.

## Success criteria for v1
- The owner can import their existing stack (412 films, 86 series and 57 artists in the fixture) in under 15 minutes. The old apps stay untouched.
- A new episode airs, is grabbed, downloaded, imported, renamed, subtitled, and the media servers refreshed, with no human involved. Every step is visible in Activity and History.
- Manual search explains every rejected release in plain words.
- Household members can request on a phone and get a notification when it's ready.
- Recyclarr can sync quality profiles and custom formats against the compat API.
- Cold start under 2 s and under 150 MB RAM idle with a 10k-item library.
