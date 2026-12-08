# Architecture — StayArrwhile

## 1. Shape
```
                 ┌──────────────────────── one Go process ───────────────────────────┐
 Browser/PWA ──► │ HTTP router (/api/v1, /api/v3 compat, /prowlarr compat, /feeds, SSE) │
                 │   │                                                                  │
                 │   ├─ services: library · metadata · indexers · decision · downloads  │
                 │   │            import · subtitles · requests · users · notify        │
                 │   │            mediaserver · migrate(*arr) · system                  │
                 │   ├─ scheduler + job runner (DB-backed queue, worker pools)          │
                 │   ├─ event bus (in-process pub/sub) ──► SSE, notify, mediaserver     │
                 │   └─ SQLite (WAL) via sqlc                                           │
                 └───────────────────────────────────────────────────────────────────┘
   outbound: TMDB · MusicBrainz/CAA · indexers (+FlareSolverr) · qBittorrent/SABnzbd/…
             Jellyfin · Plex (plex.tv) · OpenSubtitles · Discord/ntfy/SMTP/webhooks
```
There is one process and one database. Everything that takes longer than a request becomes a **job**. Everything that changes state publishes an **event**.

## 2. Stack
| Layer | Choice | Why |
|---|---|---|
| Language | Go 1.23+ | Single static binary, low RAM, good concurrency for parallel indexer search |
| HTTP | `net/http` (1.22 routing patterns) + small middleware; or `chi` | Keep it boring |
| DB | SQLite, `modernc.org/sqlite` (pure Go), WAL, `busy_timeout=5000`, `foreign_keys=on` | No cgo, single file, easy backups |
| SQL | `sqlc` for queries, `goose` migrations embedded with `embed.FS` | Typed queries, forward-only migrations |
| API contract | `openapi.yaml` → `oapi-codegen` (server types) and `openapi-typescript` (web client) | One source of truth |
| Live updates | Server-Sent Events `/api/v1/events` | Simple, works through proxies |
| Web | React + TypeScript strict, Vite, TanStack Router + Query, Tailwind (token theme), Radix UI, `cmdk`, Motion | See DESIGN-SYSTEM.md |
| Packaging | `go:embed` the built web app; multi-stage Dockerfile; distroless or alpine base; volumes `/config`, `/media` | One image |

## 3. Repo layout
```
cmd/stayarrwhile/main.go         # flags/env → config → wire services → serve
internal/
  config/        # env + /config/config.yaml, defaults, validation
  db/            # open, pragmas, migrations/ (goose), queries/ (sqlc), gen/
  auth/          # sessions, argon2id, API keys, Jellyfin & Plex sign-in, roles
  api/           # /api/v1 handlers (thin), openapi.yaml, SSE
  compat/        # sonarrv3/, radarrv3/, prowlarrv1/, feeds/ (torznab, newznab out)
  library/       # films, series/seasons/episodes, artists/albums/tracks, files, tags
  metadata/      # tmdb/, musicbrainz/, coverart/, ffprobe/  (rate-limited clients + cache)
  audio/         # audio tags and streams: ffprobe, else a pure-Go FLAC/MP3 reader (phase 8); reads only, never writes tags
  mediainfo/     # the file facts (v0.3.2): one stored shape for media_files.mediainfo_json, the ffprobe runner and video parse, readers for Radarr's/Sonarr's mediaInfo; fakeprobe/ is the fake ffprobe's brain
  filefacts/     # the one reader and writer of the file facts: a read after each import, "Read file details" (job file_facts), pause; stat and ffprobe only, never a write under a media folder
  parser/        # release-name parser (see DECISION-ENGINE.md)
  decision/      # specs, ranking, quality defs/profiles, custom formats, delay profiles
  indexers/      # newznab/, torznab/, cardigann/ (YAML engine), flaresolverr/, health
  downloads/     # clients: qbittorrent/, sabnzbd/, nzbget/, transmission/; queue tracker
  importer/      # completed-download handling, hardlink/copy/move, rename, recycle bin
  migrate/       # read-only import from Sonarr/Radarr/Lidarr/Prowlarr/Bazarr/Seerr
  subtitles/     # providers (opensubtitles/), sync (ffsubsync/alass wrapper), embedded detect
  requests/      # requests, approvals, quotas, watchlist sync
  discover/      # Discover (F2): TMDB rows, seeds and the detail, with each title's request state
  mediaserver/   # jellyfin/, plex/, emby/ — libraries, refresh, play links, auth
  notify/        # discord/, ntfy/, smtp/, webhook/, routing matrix, quiet hours, digest
  forecast/      # calendar + storm-warning rules
  scheduler/     # cron-like schedules → jobs
  jobs/          # queue, workers, retries, progress, cancellation
  events/        # typed events + bus
  system/        # CPU sampler, cgroup memory, hardlink test, about; the System screen reads these
  health/        # health registry: cheap providers + probes (job health_checks), health.changed events (phase 9)
  backup/        # backup zips (VACUUM INTO + manifest with row counts and checksums), verify, stage, restore at startup (phase 9)
  update/        # opt-in release check against an address the owner sets; never installs (phase 9)
  logging/       # slog setup, secret redaction, the in-memory ring and rolling files
  httpx/         # shared HTTP client: timeouts, retries, rate limiters, UA, proxy
web/
  src/app/ routes/ features/<area>/ components/primitives/ api/(generated) styles/tokens.css
testdata/
  parser/*.jsonl  migrate/<app>/<version>/*.json  cardigann/*.yml  ffprobe/*.json (recorded ffprobe output, hand-written; never from real media)
deploy/ Dockerfile docker-compose.yml docker-compose.dev.yml cosign.pub windows/
docs/ (this pack)  docs/design/ (reference screens, fixtures)
```

## 4. Data model (core tables)
IDs are integer PKs. Timestamps are UTC unix ms. Flexible provider data goes in JSON columns, kept small.

**Identity and settings**
- `users(id, name, role[owner|admin|member|kids], auth_source[local|jellyfin|plex], external_id, password_hash, created_at, suspended)`
- `sessions(id, user_id, token_hash, expires_at, ua, ip)`, `api_keys(id, name, key_hash, last4, scopes, created_at)`
- `settings(key, value_json)`: general, naming, media management, UI.
- `secrets(id, ref, ciphertext)`: AES-GCM with a key in `/config/secret.key`.

**Library**
- `root_folders(id, path, kind[film|tv|music], default_profile_id)`
- `films(id, tmdb_id, imdb_id, title, sort_title, year, status, monitored, profile_id, root_folder_id, path, added_at, digital_release, physical_release, cinema_release, minimum_availability, tags, tagline, collection_id, collection_checked_at)`. `collection_id` is the film's TMDB collection (v0.3.2, migration 00017); `collection_checked_at` is 0 until TMDB has been asked
- `collections(tmdb_id, name, overview, poster_path, backdrop_path, parts_json, refreshed_at)` (v0.3.2): a TMDB collection some film here belongs to, with the TMDB ids of its parts. Films shows it as a row once two of its films are here
- `series(id, tmdb_id, tvdb_id, title, year, status, type[standard|daily|anime], monitored, monitor_new[all|future|none], profile_id, root_folder_id, path, season_folder, network, air_time, tz)`
- `seasons(id, series_id, number, monitored)`
- `episodes(id, series_id, season_number, episode_number, absolute_number, air_date_utc, title, monitored, file_id, still_path)` (`still_path` from v0.3.2: the episode row's picture)
- `artists(id, mbid, name, sort_name, clean_name, disambiguation, artist_type, country, genres_json, alt_names_json, monitored, monitor_new[all|none], profile_id, metadata_profile_id, root_folder_id, path, allow_discography, refreshed_at, last_search_at)` (phase 8)
- `albums(id, artist_id, mbid (the release group), title, primary_type, secondary_types_json, release_date, release_at, year, monitored, selected_release_id, release_locked, cover_state, last_search_at, release_searched_at)`: one row per MusicBrainz release group the artist's metadata profile allows
- `album_releases(id, album_id, mbid, title, status, country, date, formats, label, track_count, disc_count, duration_ms)`: the editions; StayArrwhile picks one (official, the owner's country or worldwide, digital or CD, the common track count, the original date) unless `release_locked`
- `tracks(id, album_id, release_id, mbid, recording_mbid, disc, number, position, title, duration_ms, file_id)`
- `metadata_profiles(id, name, types_json)` (release types that become albums; "Albums + EPs" is the default), `music_quality_definitions(quality_id, title, min_size, preferred_size, max_size)` (MB per album minute); music qualities are Lidarr's ids + 300 in the shared catalogue, and `quality_profiles.kind = 'music'` keeps music profiles apart
- `media_files(id, kind, path, size, quality_id, revision[version,proper,real], cf_score, release_group, scene_name, languages, mediainfo_json, date_added, probed_at, probe_size, probe_mtime, probe_error, probe_tries)`. For films and episodes `mediainfo_json` is the file facts (v0.3.2, `mediainfo.Facts`): container, duration, the video stream (size, codec, bit depth, HDR kinds, Dolby Vision profile, frame rate), each audio track, the embedded subtitle tracks, and the size, modified time and time of the read. `mediainfo.Decode` also reads the shapes stored before it: Radarr's and Sonarr's `mediaInfo` (kept by the import) and the subtitle service's probe. The `probe_*` columns are the bookkeeping of "Read file details" (§5)
- `tags(id, label)`, `item_tags(item_kind, item_id, tag_id)`

**Decisions**
- `quality_definitions(id, name, source, resolution, modifier, min_mb_per_min, preferred_mb_per_min, max_mb_per_min, rank)`
- `quality_profiles(id, name, kind, upgrade_allowed, cutoff_quality_id, min_format_score, cutoff_format_score, min_upgrade_format_score, language, fallback_json)`; `fallback_json` is the profile's own fallback (F16, v0.4.3: `{allow, afterDays, minSeeders}`), '' for the suggestion worked out from the ladder
- `quality_fallbacks(item_kind[film|series|album], item_id, state[on|off], decided_by[autopilot|owner|card], since)`: the titles that take their profile's fallback now (on), or that the owner kept to the profile's own (off); a row ends once the title has its file (DECISION-ENGINE.md §3)
- `misfit_files(file_id → media_files, reasons_json, checked_at, asked_at, kept, searched_at, search_note)`: film and episode files that don't fit their title's profile as it stands today, with why in words; a file that fits has no row (one a person keeps keeps its row, with no reasons, `[]`), and the row goes with its file. "Score and check files" (`rescore_files`) and the import write it; `kept` is a file a person chose to keep as it is, never replaced (DECISION-ENGINE.md §3)
- `fit_replaced(id, file_id → media_files ON DELETE SET NULL, item_kind[film|episode], item_id, replaced_at, from_release, from_reasons_json)`: files that came in by a replace of one that didn't fit; the record outlives the file, and its file_id goes with it so another file given that id doesn't inherit it
- `quality_profile_items(profile_id, quality_id|group_name, allowed, position)`
- `custom_formats(id, name, include_when_renaming, specs_json)`, `profile_format_scores(profile_id, custom_format_id, score)`
- `delay_profiles(id, order, preferred_protocol, usenet_delay_min, torrent_delay_min, bypass_if_highest_quality, bypass_if_cf_score_above, tags)`
- `blocklist(id, item_kind, item_id, source_title, indexer_id, protocol, reason, added_at)`

**Indexers and downloads**
- `indexers(id, name, kind[newznab|torznab|cardigann], definition_id, settings_secret_ref, priority, enabled, protocol, tags, flaresolverr)`
- `indexer_status(indexer_id, disabled_until, failure_count, last_error, avg_ms)`, `indexer_stats(indexer_id, day, queries, grabs, failures)`
- `download_clients(id, kind, name, settings_secret_ref, categories_json, priority, enabled, remove_completed)`
- `remote_path_mappings(id, host, remote_path, local_path)`
- `downloads(id, client_id, download_id, protocol, item_kind, item_ids_json, release_json, status[queued|downloading|paused|completed|importing|imported|failed|blocked], progress, size, eta_s, error, grabbed_at, updated_at)`
- `history(id, at, item_kind, item_id, event[grabbed|imported|upgraded|failed|deleted|renamed|blocked|subtitle], data_json, download_id)`

**Subtitles, requests, notifications, media servers**
- `subtitle_profiles(id, name, languages_json, forced[no|also|only], hearing_impaired[avoid|prefer|only], min_score)` and `subtitle_assignments(target_kind[quality_profile|film|series], target_id, profile_id|NULL=none)`: a film or series without a row uses its quality profile's; a quality profile without one uses the default in the `subtitles` settings (phase 7)
- `subtitle_files(id, media_file_id, lang, forced, hi, source[embedded|sidecar|download], path, stream_index, provider, provider_id, release_name, score, hash_match, sync[none|synced|failed|skipped], offset_ms, problem, resolved)`; `subtitle_searches(media_file_id, lang, forced, result, detail, best_score)`, `subtitle_blocklist(media_file_id, provider, provider_id)`, `subtitle_providers(name, enabled, settings_json, quota_total, quota_remaining, quota_reset_at, status)`. Embedded tracks come from ffprobe (`media_files.mediainfo_json` keeps the probe)
- `requests(id, user_id, kind, tmdb_id|mbid, item_id, seasons_json, profile_id, status[pending|approved|declined|searching|available|failed], created_at, decided_by, decided_at, source[web|watchlist], options_json, added_by)`. `options_json` is what "Add with…" chose (folder, followed, future seasons, search now) and `added_by` is the admin who added it for someone else (v0.3.2, item 56)
- `add_choices(user_id, kind, choice_json, updated_at)` (v0.3.2): each person's last "Add with…" choice per kind. Only the dialog reads it; one click always uses Profiles · Defaults
- `quotas(user_id, kind, limit, period_days)`, `user_permissions(user_id, perm)`, `user_profiles(user_id, profile_id)`
- `notify_channels(id, kind, name, settings_json, secret_ref, enabled)` (one per kind), `notify_routes(event, channel_id)`, `notify_outbox(event, channel_id|user_id, target, status[held|queued|sent|failed|skipped], release_at)`; quiet hours, exceptions and the digest are the `notifications` settings document (phase 6)
- `request_votes(request_id, user_id)` ("Me too"), `watchlist_items(user_id, server_id, guid, outcome)` (the Plex watchlist ledger)
- `media_servers(id, kind[jellyfin|plex|emby], name, url, token_secret_ref, enabled, refresh_on_import, watchlist_sync)`, `media_server_libraries(server_id, library_key, kind, root_folder_id)`
- `user_links(user_id, server_id, external_id, display_name, token_secret_ref, watchlist_sync)`, `media_server_items(server_id, item_kind, item_id, external_id)` (Play links, cached)

**System**
- `jobs(id, kind, args_json, status[queued|running|done|failed|cancelled], priority, run_after, attempts, progress, message, started_at, finished_at, parent_id)`
- `schedules(kind, interval_s, last_run, next_run, enabled)`
- `migrate_runs(id, started_at, source_json, plan_json, decisions_json, status, report_json)`
- `migrate_items(source, kind, source_id, run_id, app, title, outcome[imported|merged|carried|skipped|failed], target_id, reason, payload_json, consumed_at)`: the import ledger, one row per item read from an old app, written in the same transaction as the rows it produced (so a killed run resumes without duplicates). Items with no table yet are **carried**: the whole record waits in `payload_json` until its phase imports it and sets `consumed_at` (series → 4, indexer proxies → 5, Seerr users/requests → 6, Bazarr profiles → 7, artists → 8). Phase 3 doc, "Data with no home yet".
- Backups are **files, not a table** (phase 9): `/config/backups/stayarrwhile-YYYYMMDD-HHMMSS-<kind>.zip`, kind scheduled, manual, pre-update, safety or uploaded. Each zip holds `stayarrwhile.db` (`VACUUM INTO`), `secret.key`, `config.yaml`, `settings.json` (secrets redacted, for reading) and `manifest.json` (version, schema, per-table row counts and SHA-256 checksums). A restore verifies the zip (hash, `integrity_check`, schema not newer than the binary, table checksums), takes a safety backup, stages the files in `/config/restore-pending`, and the restart applies them before the database opens (rolling back if anything fails). A version change takes a pre-update backup after the database opens and before migrations run; the running version is kept in `settings.app_version`. Scheduled and manual backups keep N (default 14), the other kinds 5.

## 5. Jobs and scheduler
- `jobs` is the single queue. Workers are pools per kind with concurrency limits:
  - search: 3
  - metadata: 4, with MusicBrainz at 1 rps globally (one spacer for the whole process; a mirror: 10 a second; 503 and 429 back off, honouring Retry-After)
  - import: 2
  - subtitles: 2
  - forecast: 1 (the storm warnings alone, so they never queue behind metadata; v0.2.4)
  - filefacts: 2 ("Read file details" keeps one for hours at a few files a minute; the other reads the files an import just placed; v0.3.2)
  - move: 1 (moving titles' folders to another root folder, bound by the disks; each holds the title's import lock while its files move; v0.4.3, item 104)
- Jobs report progress, which is published as events and shown as segmented bars.
- Jobs are idempotent and retried with exponential backoff (max 5).
- Duplicate guard: the same kind with the same args is not queued twice.
- Default schedules (editable on the General screen):

  | Schedule | Interval |
  |---|---|
  | RSS sync | 15 min |
  | Missing search | 6 h (batches of 20) |
  | Upgrade search | 12 h |
  | Refresh metadata | 24 h |
  | Disk scan | 12 h |
  | Download-queue poll | 5 s while active, 60 s idle |
  | Backup | daily 03:00, keep 14 |
  | Weekly digest | Sun 09:00 |
  | Subtitle search (missing + better matches) | 6 h, at most 100 provider searches a run |
  | Storm-warning evaluation | after each metadata refresh and hourly |
  | Health checks (probes) | 5 min, at startup, and "Check now" (phase 9) |
  | Update check | daily 06:00, only when the owner turned it on (phase 9) |
  | Read file details | 24 h, and a minute after the first start (v0.3.2) |
  | Read film collections | once, at start-up, while a film here has never been checked (v0.3.2); not on a schedule |

- **Read file details** (`file_facts`, v0.3.2) reads what each film and episode file is with ffprobe and stores it in `media_files.mediainfo_json` (one shape, `internal/mediainfo`):
  - **Read-only on the media.** It stats a file and runs ffprobe on it. It never creates, changes, moves, renames or deletes anything under a media folder, and writes only to the database.
  - **One file at a time, paced by Background work:** Gentle is one file every 20 s (three a minute), Normal one every 2 s. It waits while an import is placing files, and its ffprobe runs at the lowest CPU priority and in the idle I/O class.
  - **Resumable.** Progress is per file (`probed_at`, `probe_size`, `probe_mtime`, `probe_error`, `probe_tries` on `media_files`), so a restart carries on where it stopped and a file is read again only when its size or modified time changes. A file ffprobe can't read keeps its error in plain words and is tried again after 30 days, three times in all. A file that isn't on disk is skipped.
  - **Pausable.** `POST /system/file-facts/pause` and `/resume`; the pause is a setting, so it survives restarts and scheduled runs. `GET /system/file-facts` says where it is ("Read 120 of 4,180 files").
  - A film or episode StayArrwhile imports is read right away by a second job (`file_facts_files`), off the import's path: a missing or failing ffprobe never blocks or fails an import.
  - Without ffprobe nothing is read or marked, "your copy" says what the release name says, and Health has one line for it.
- **Startup:** run migrations, mark stale `running` jobs as `queued`, re-attach to client queues.

## 6. Events
- Typed structs are published on an in-process bus. Subscribers:
  - the SSE broadcaster (filtered by the user's role)
  - the notifier (routing matrix, quiet hours)
  - the media-server refresher
  - the forecast re-evaluator
  - the history writer
- Core events:
  - `release.grabbed`, `download.progress`, `download.completed`, `import.done`, `import.blocked`, `upgrade.done`
  - `item.added`, `item.deleted`
  - `request.created`, `request.decided`, `request.available`
  - `health.changed`, `storm.warning`, `job.progress`
  - `subtitle.done`, `subtitle.failed` (phase 7)
  - `file.facts` (v0.3.2): a file's facts were read (`mediaFileId`, `kind`, `itemId`, `ok`), or "Read file details" started, stopped, paused or resumed (`status: true`, admins only)
  - `indexer.status`, `client.status`

## 7. HTTP API
- **`/api/v1` (native)**
  - Resources: `films`, `series`, `episodes`, `artists`, `albums`, `files`, `search` (⌘K), `releases` (manual search), `queue`, `history`, `forecast`, `wanted`, `requests`, `users`, `indexers`, `clients`, `profiles`, `custom-formats`, `settings/*`, `mediaservers`, `notifications`, `system/*` (health, jobs, backups, logs), `migrate/*` (scan, plan, run), `setup/*`, `events` (SSE).
  - Auth: session cookie (`HttpOnly`, `SameSite=Lax`, `Secure` behind TLS), or the `X-Api-Key` header / `?apikey=`.
  - Errors use problem+json, with a human `detail` and `fix` hint.
  - **A title's page** (v0.3.2): `GET /titles/{film|series}/{tmdbId}` is one answer for a title whether the library has it or not (Discover's facts, cast and crew with the director first, the trailer's address, a logo that passed the server's light-ink check, the collection, the library's own facts and, for a film, its copy). `GET /people/{id}` and `GET /collections/{id}` list titles through the same age-limit and page-access filter as Discover. `GET /requests/add-options?kind=` is what the Add dialog may offer the caller. For anyone but the owner and admins, the title, film and episode answers leave out the file's name, folder, release group, score and import source (`internal/api/householdcopy.go`).
- **Compat, `/api/v3` (Sonarr / Radarr shapes)**
  - Endpoints:
    - `system/status`
    - `series`, `series/lookup`, `episode`, `episodefile`
    - `movie`, `movie/lookup`, `moviefile`
    - `calendar`, `queue`, `history`, `wanted/missing`
    - `command` (RefreshSeries, SeriesSearch, MoviesSearch, EpisodeSearch, RssSync)
    - `qualityprofile`, `qualitydefinition`, `customformat`, `rootfolder`, `tag`, `language`
    - `config/naming`, `release` (GET/POST)
  - The service is chosen by the path prefix:
    - `/sonarr/api/v3/…` and `/radarr/api/v3/…`: same handlers with a different projection
    - `/api/v3/series` (Sonarr) and `/api/v3/movie` (Radarr): unambiguous at the root
  - Contract tests against JSON fixtures captured from real Sonarr/Radarr (`testdata/compat`).
- **Compat, Prowlarr `/api/v1`** under `/prowlarr`: `indexer`, `search`, `system/status`, plus per-indexer Torznab/Newznab feeds `/feeds/{id}/api?t=caps|search|tvsearch|movie|music` (also at Prowlarr's `/prowlarr/{id}/api`) and aggregated ones at `/feeds/all`, `/feeds/torrents` and `/feeds/usenet`. Feed download links point back at `/feeds/{id}/dl/{token}` (the indexer's link, encrypted), so indexer keys and cookies never leave the box.
- **Webhooks in:** Plex/Jellyfin library events (optional), and download-client completion hooks (optional; polling is the default).

## 8. Security
- Passwords use argon2id. Sessions are random 256-bit tokens, stored hashed.
- Login is rate-limited and locks out after 10 failures for 15 min.
- Roles:
  - **owner:** everything
  - **admin:** everything except owner transfer and restore
  - **member:** browse, request, own profile
  - **kids:** browse filtered by certification, request with approval
- Every compat and API-key route is checked against key scopes.
- Who may call each `/api/v1` operation is its `x-access` in `openapi.yaml`, checked as every kind of caller by `TestPermissionMatrix` (§13).
- Secrets are encrypted at rest and redacted in logs and exports (`••••last4`).
- SSRF guard for user-entered URLs: allow LAN and the configured hosts; block link-local and metadata IPs.
- CSRF protection: SameSite cookies + an `Origin` check on state-changing requests.

## 9. Files and import safety
- Hardlink when source and destination share a filesystem (check `st_dev`). Otherwise copy and verify size, then delete the source only if the client has finished seeding (torrent) or always (usenet).
- A move never replaces: every rename or move of a library file, or of a file in a folder the owner chose, goes through `fsx.RenameNoReplace`, which refuses when anything is at the destination: atomically where the system can, otherwise with the gap narrowed to a moment and anything that arrives kept (§13).
- Never overwrite: the new file is first staged next to its destination (`<name>.stayarr-<token>.partial`, no leading dot, because NAS shares hide or refuse dot-files). Only then does the old file go to the recycle bin (`/media/_recycle` by default, retention from settings, checked when saved), and the staged file is renamed into place. If that fails, the old file is put back (v0.1.3).
- Permissions: optional chmod/chown from settings.
- A free-space floor refuses grabs below it (default 100 GB).
- Disk scan: files on disk without a DB entry → "unmapped" (offer import); DB entries without a file → mark missing and emit a warning.

## 10. Observability
- `slog` JSON to stdout, plus an in-memory ring buffer (last 10k lines) for the Logs screen, plus a rolling file in `/config/logs`.
- Health checks run every 5 min and on demand: indexers, clients, media servers, metadata reachability, disk space, root folders writable, hardlink capability, recycle-bin size, update availability (opt-in).
- `/api/v1/system/status` reports version, uptime, DB size and WAL, CPU (sampled every 10 s, with the 24 h peak), memory (cgroup anon memory in Docker, else the Go runtime), the job queue and the compatible APIs.
- Health (phase 9): providers answer from state already in memory (clients, media servers, indexers, subtitles, backups, updates, a restore); probes that touch disks or the network (root folders and the hardlink test, media-server pings, metadata) run as the `health_checks` job and are cached. Each problem carries a link to the screen that fixes it; changes publish `health.changed`.

## 11. Configuration
- Env vars override `/config/config.yaml`:
  - `STAYARR_PORT=6262`
  - `STAYARR_BIND=0.0.0.0`
  - `STAYARR_URL_BASE`
  - `STAYARR_TRUSTED_PROXIES` (reverse proxies beyond loopback whose forwarded headers are believed)
  - `STAYARR_CONFIG=/config`
  - `STAYARR_LOG_LEVEL=info`
  - `TZ`
- First run: if there is no owner user, every route redirects to `/setup` (the 6-step wizard in the reference screens).

## 12. Testing strategy
- **Parser:** a JSONL corpus with thousands of names, golden outputs and a property test (never panics).
- **Decision engine:** scenario tests (profile + existing file + candidate releases → expected decision and reasons).
- **Clients and services:** `httptest` fakes recorded from real APIs, covering qBittorrent WebUI v2, SABnzbd, TMDB, MusicBrainz, Jellyfin, Plex, Newznab/Torznab XML and OpenSubtitles. They are checked to be no kinder than the real services (§13).
- **Importer:** a temp filesystem. Run hardlink and cross-device fallback both ways.
- **Migrate:** fixture JSON from each *arr API version → expected plan.
- **Web:** Vitest + Testing Library for logic, Playwright smoke tests for key flows (setup, add film → grabbed → imported via fakes, approve request), and axe-core checks on every route.

## 13. Rules the audit taught us
The v0.4.3 audit (field notes items 125–138 and 155–163) found bugs in classes, not one by one. Each rule below closes a class and names the test that holds it. A fix that finds a new class adds a rule here, with its test (F35 stage 2).

- **Who may call what is written down.** Every operation in `openapi.yaml` has an `x-access` row (`public`, `user`, `person`, `page:<pages>`, `admin`, `adminPerson`, `owner`; described in the spec's `info`).
  - `TestPermissionMatrix` calls every operation as 14 kinds of caller (signed out, kids, members per page, a member who may decide requests, an admin, the API key, the owner) and checks each answer against the row.
  - Signed in with Plex or Jellyfin, the owner is the owner: no operation refuses them, and no request asks for the caller's own password except changing it, since that owner may never use theirs (`TestAnOwnerWhoSignsInWithPlexOrJellyfinMayDoAllTheOwnerMay`, `TestNoRequestAsksForYourOwnPasswordButChangingIt`).
  - A refusal comes before anything in the request is read: 401 signed out, else 403 (`TestDecidingRequestsChecksThePermissionFirst`).
  - A new operation without a row fails `TestEveryOperationSaysWhoMayCallIt`.
  - The API key acts as an admin but is no one: it never becomes or makes a signed-in person, nor brings an admin back. It has no account of its own; it is refused wherever something adds an account, sets someone's password, links an account or runs an import (which brings people in, Seerr's admins as members); and suspending an admin or lifting an admin's suspension is the owner's alone, as making or unmaking one is (item 159 A-1; `TestOnlyTheOwnerLinksAccountsToTheOwnerOrAdmins`, `TestTheAPIKeyNeverMakesOrRestoresAPerson`).
  - Nor does it change who is trusted or how people sign in: General's Security group, the public URL, the address and port StayArrwhile listens on, household sign-in, and a media server's address, sign-in and on/off switches refuse it when a save changes them from what is in effect, as Settings shows it (sent back as they are, they stay open to scripts); and connecting or disconnecting a media server needs a person (`internal/api/keytrust.go`; `TestTheAPIKeyCantChangeWhoIsTrustedOrHowPeopleSignIn`, `TestTheAPIKeySeesGeneralAsItIsInEffect`).
- **One title, one turn.** Grabs, imports, searches, subtitle work, removes and moves of one title take that title's `itemlock` turn, so two of them never interleave on its files (D-9, M-2, M-3). Turns aren't re-entrant: code that already holds a title's turn never asks for it again (148). A pass over many albums or held releases never waits for a turn, since a move holds every album of its artist (and a series' turn for all its episodes): a busy title is left for the next pass, and its held releases are kept (`TestNoPassWaitsOutAMove`). Held by `TestASearchAndAnImportForOneFilmTakeTurns`, `TestTwoImportsForOneFilmTakeTurns` and `internal/itemlock`'s tests.
- **A change while a job finishes runs it again.** A job that re-evaluates what has changed (re-scoring, storm warnings, a title's search, a download's import) is a `Rerun` kind: asked for while it runs, it runs once more, however often it was asked; asked for while it finishes, it waits and runs anew (item 159 A-2). Held by `TestEveryJobThatReevaluatesOnChangeIsARerunJob` and `TestAChangeWhileAJobFinishesRunsItAgain`.
- **Fakes are no kinder than the real service.** The qBittorrent, SABnzbd and MusicBrainz fakes are checked against what the real services answer, kept as field names and JSON types in `testdata/fakes`, read from their source and documentation. A fake may leave fields out. It never sends a field, type, state or status the real one doesn't, and it always sends what StayArrwhile reads (`TestQBitIsNoKinderThanQBittorrent`, `TestSABIsNoKinderThanSABnzbd`, `TestMusicBrainzFakeIsNoKinderThanMusicBrainz`; Plex, Jellyfin and TMDB by their shape tests). Where the docs and the source disagree, the source wins: the audit's C1 findings came from fakes kinder than the real thing.
- **A clean-up deletes only on a client's positive word.** A download folder is removed only after the client has said nothing it holds uses the path (at it, inside it or around it), never on an error or a silence (D-2, D-3, D-4). Held by `TestACrossSeedKeepsTheFolderAClientDroppedTorrentLeft` and `TestALeftoverIsNeverAFolderTheClientUses`.
- **An unreachable root is never written through.** A move, or anything else that rewrites where a title's files are, skips a root that isn't mounted, and fails a title whose folder isn't there while it has files on record ("is the share mounted?"); records are never repointed at files that didn't move (M-1; `TestMoveFromAnUnmountedFolderMovesNothing`).
- **An import never lands on another title's file.** Before a file is placed, a file already at its destination that another film, episode or track holds stops the import in Needs you ("name_taken") rather than going to the recycle bin (item 150's neighbour; `TestAnImportNeverLandsOnAnotherTitlesFile`). An episode TMDB renumbered moves with its file, which is marked and, with "Rename imported episodes" on, renamed to match once the new numbering has held for half a day (a change TMDB takes back sooner renames nothing, and its marks go), in the series' turn, in chains that never land one file on another (a loop of names goes through a temporary one), never over a file it doesn't move, and with everything named after the file or none of it (`TestRenumberedEpisodeFilesTakeTheirNewNames`, `TestSwappedEpisodesSwapNames`, `TestASidecarThatCantFollowKeepsItsVideoWhereItIs`). A row TMDB no longer lists gives its place to a renumbered episode only when it holds nothing; one with a file or a download holds the renumbering, and then nothing is saved over the rows by number, so no file is ever handed to another episode (`TestARenumberingTMDBTakesBackIsFollowed`, `TestADroppedEpisodeWithAFileHoldsTheRenumbering`). The rename is recorded as under way before the file moves, so a stop in the middle is finished by the next refresh, not dropped by the disk scan (`TestAStopBetweenRenameAndRecordIsFinished`); what can't be done is on the System screen, with what to do.
- **A move never replaces.** A check that nothing is at a destination, then a plain rename, left a gap in which a file could arrive and be overwritten (rename replaces: always on Linux, and on Windows Go asks it to), and libraries often sit on network shares other programs write to. Every rename or move of a library file, or of a file in a folder the owner chose, goes through `fsx.RenameNoReplace`. Where the system's no-replace rename is atomic it is used first: Windows' `MoveFileEx` without replace (the server checks, on a share too), and Linux's `RENAME_NOREPLACE` on a local filesystem (on CIFS/SMB mounts and FUSE the kernel takes the flag but can't make it atomic, so those skip it). Else a hard link, which the filesystem refuses for a taken name, then removing the source; if that removal fails the file is never left without a name. Else an exclusive, empty, marked placeholder claims the name and is checked again just before a rename onto it: that narrows the gap to a moment rather than closing it, and anything written into or put in place of the placeholder is kept and the move refused (`fsx.LeftClaim` recognises one a crash left). A rename that only changes a name's case passes through a name with `.stayarr-renaming-` beside it. Across disks it moves nothing and the caller decides. `os.Rename` (and the system calls behind it, under any import name) appears only in named functions in the app's own folders, each with its reason (`TestEveryRenameOfALibraryFileRefusesToReplace`); held by `TestAFileThatArrivesBeforeTheMoveIsKept`, `TestASourceGoneBeforeItsRemovalKeepsTheFile`, `TestAWriteIntoTheClaimIsKept`, `TestFoundMoveOntoATakenNameSaysSo`, `TestAnImportNeverReplacesAFileThatArrivesAtItsDestination`, `TestRecyclingNeverReplacesWhatIsInTheBin` and `TestAMoveNeverReplacesAFolderThatArrived`.
- **Every live update about a title names it.** An event that changes a title carries its id, so every open page refetches the right thing (W-2; `TestMoveAnnouncesEachTitle`).
- **The household sees no paths.** Member and kids views go through one filter that clears every path-bearing field, and the tests walk the JSON for paths (A-4; `TestTheHouseholdSeesNoPathWhileATitleMoves`, `TestMusicPagesLeaveOutPathsForTheHousehold`).
- **A change runs to its end when the browser leaves.** A browser cancels its requests when a page reloads or moves on, and Go cancels their contexts with them. Every request that changes something (POST, PUT, PATCH, DELETE, on every mounted API) keeps its values but not that cancellation, and stops only when StayArrwhile stops (`api.Lifetime`, the HTTP server's base context). Reads still stop with the browser. Held by `TestAChangeFinishesWhenTheBrowserLeaves` and `TestAnAddFinishesWhenThePageReloads`.
