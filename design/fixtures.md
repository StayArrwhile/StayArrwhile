# Fixture data

The invented data used across the design mockups. Use it to seed the development database and Storybook stories, so screens can be checked against the reference mockups like for like. All titles and people are made up.

## Library, queue and forecast (use consistently; all titles are invented — never use real film/show/album titles or real people)
Today: Friday 20 November 2026, 10:58 (Europe/London).
- Undertow — series 2025–, drama/mystery, airs Fridays 21:00. S1 6/6 on disk. S2: E1 Spring Tide (23 Oct), E2 The Breakwater (30 Oct), E3 Salt in the Wiring (6 Nov) on disk WEBDL-1080p ~2.2 GB each, subs EN (+CY on E1); E4 Harbour Lights (13 Nov) downloading 62%, 1.43/2.30 GB, 18.2 MB/s, ETA 00:48, qBittorrent, indexer Harbour, score 92; E5 Low Water airs tonight 21:00 (auto-grab); E6 Fog Bell 27 Nov; E7 Dead Reckoning 4 Dec; E8 Slack Water 11 Dec (finale). Profile HD-1080p upgrading to Bluray-1080p; path /media/tv/Undertow (2025); 28.6 GB, 9 files; requested by Sam, approved 2 Oct.
- Downloading now (4, total 52 MB/s): Undertow S2E4 62% (qBit 18.2 MB/s); Copper Moon (film) 18% Bluray-2160p 31 GB (SABnzbd 24 MB/s, ETA 12:10); Paper Planets S1E6–8 87% (qBit 6.1 MB/s, ETA 03:02); Brightwater (album, FLAC 24/96) 40% (SAB 4 MB/s, ETA 04:31). Queue waiting: Ferryman.
- Recently imported: Glass Harbour (film 2025, Bluray-1080p 11.2 GB), Eleven Bells (S3, WEBDL-2160p 64 GB), Kestrel (film 2024, Remux-2160p 58 GB), Saltwater Kings (S1, 22 GB), Moth & Lantern (album 2026, FLAC 16/44 410 MB), The Quiet Year (film 2023, 9.8 GB).
- Wanted/missing (5): Northlight (film 2024, wants 2160p, 0 accepted, retry 2h), The Long Static (has 720p, cutoff 1080p unmet, score 40/100, stalled torrent on Lighthouse), Fathom (not released digitally), Low Orbit S1E6 (3 releases rejected — wrong language; one import blocked as a 48 MB sample), Wren (film, 0 found, retry 6h).
- Requests: Halcyon Road (film, Mia, 4K profile, approved, digital release Tue 24 Nov), Saltmarsh (Sam, PENDING approval, quota 1 of 3), Ferryman (Sam, approved, searching), Little Thunder (Theo, kids profile, available), Kite Season (Mia, waiting). Users: H (owner/admin), Sam, Mia, Theo (kids).
- Forecast: Fri 20 Undertow S2E5 21:00 + Paper Planets S1E8 (aired, downloading) + Brightwater album out today (downloading); Sat 21 Saltwater Kings S2E1 premiere 20:00; Sun 22 Signal Fires S2E9 “Ember” 21:00; Mon 23 Low Orbit S1E7 22:00 + Kite Season Blu-ray; Tue 24 Halcyon Road digital (risk: 4K unlikely day one); Wed 25 The Northern Arc album “Nightswimmer”; Thu 26 Eleven Bells S4E1 premiere (risk: season pack won’t exist for weeks) + Fathom digital.
- Indexers: Harbour (Newznab, 210 ms, healthy), Gull (Newznab, 340 ms), Lighthouse (Torznab via FlareSolverr, slow 2.1 s), Breakwater (Torznab, rate-limited, retry 14:20), Pier (Torznab, disabled). Clients: qBittorrent (2 active, 24 MB/s), SABnzbd (2 active + 1 queued, 28 MB/s).
- Disk /media: 6.2 of 8.0 TB used, 1.8 TB free. Library: 412 films, 86 series, 57 artists.
- Music: The Northern Arc — 6 albums (e.g. Lowland Static 2016, Copper Wire Hymns 2018, Tidewater 2020, Glass Weather 2022, Northern Arc Live at Pier Hall 2024, Nightswimmer 2026 releasing Wed 25 Nov, monitored). Brightwater — album "Brightwater" (2026) downloading. Moth & Lantern — on disk.
Poster/backdrop artwork = placeholder geometry made with CSS (coloured blocks, circles, half-discs, rings) with the title set in type; NO <img>, no external images. Real builds will use TMDB/MusicBrainz art.


## Setup, import, connections, notifications and users
- **Existing *arr stack (for import):** all on host 192.0.2.20
  - Sonarr v4 :8989: 86 series, 2 quality profiles (HD-1080p, Ultra-HD), 1 root folder /media/tv
  - Radarr v5 :7878: 412 films, 3 profiles (HD-1080p, UHD-2160p, Kids), root folder /media/films
  - Lidarr v2 :8686: 57 artists, metadata profile "Standard", root folder /media/music
  - Prowlarr v1 :9696: 5 indexers (Harbour, Gull, Lighthouse, Breakwater, Pier), FlareSolverr at :8191
  - Bazarr :6767: language profile "English + Welsh"
  - Seerr :5055: 3 users (Sam, Mia, Theo), 41 requests
  - 23 custom formats, synced from TRaSH Guides
- **Import conflicts to resolve:**
  - Sonarr and Radarr both have a profile called "HD-1080p" (merge or keep separate)
  - Lidarr "Standard" metadata profile has no direct equivalent (map to "Albums + EPs")
  - 3 Radarr films point at files that no longer exist
  - Bazarr's "English + Welsh" profile maps to a subtitle profile
- **Import promise:** the importer only READS from the old apps. They keep running untouched, and nothing is deleted.
- **Media servers:** Jellyfin and Plex are both first-class connectors, and both are connected:
  - Jellyfin "Harbour House" at http://192.0.2.10:8096
  - Plex "Harbour House (Plex)" at http://192.0.2.10:32400, signed in via plex.tv, watchlist sync on
  - Each has 3 libraries mapped (TV, Films, Music). Emby is optional and not connected.
- **Download clients:**
  - qBittorrent 192.0.2.20:8080, category "stayarr-tv / stayarr-films / stayarr-music"
  - SABnzbd 192.0.2.20:8085, same categories
  - Remote path mapping: /downloads → /media/downloads
- **Naming:**
  - Series pattern: `{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]`
  - Series preview: `Undertow (2025)/Season 02/Undertow - S02E04 - Harbour Lights [WEBDL-1080p].mkv`
  - Film pattern: `{Movie Title} ({Release Year})/{Movie Title} ({Release Year}) [{Quality Full}]`
  - Hardlinks on; recycle bin at /media/.recycle, emptied after 7 days
- **Notifications:**
  - Channels: Discord (#media, webhook connected), ntfy (topic "stayarrwhile-h"), email (owner@home.lan, needs SMTP), generic webhook (off)
  - Events: Grabbed, Imported, Upgraded, Failed / import blocked, Request submitted, Request approved, Health warning, Storm warning, Weekly digest (Sunday 09:00)
  - Quiet hours 23:00–07:00, except Failed and Health
- **User detail, Sam:**
  - Role Member; signs in with Jellyfin; joined 2 Oct 2026
  - Quotas: films 3/week (1 used), series 2/week (0 used); auto-approve off; allowed profiles HD-1080p only
  - 14 requests total: 12 available, 1 searching (Ferryman), 1 pending (Saltmarsh)
  - Notifications to Sam: request approved / available, via Jellyfin and email

