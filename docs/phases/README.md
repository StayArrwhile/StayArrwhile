# Build phases

Work in order. Each phase ends when every box in its checklist is ticked: tests pass, it runs in Docker, and it has been checked against the reference screens. Tick boxes in these files as you go, adding a one-line note and the commit hash.

| # | Phase | Outcome |
|---|---|---|
| 1 | [Foundation](phase-1-foundation.md) | Binary, DB, auth, jobs, events, app shell, design primitives, setup wizard skeleton |
| 2 | [Films end to end](phase-2-films.md) | Add a film → search → grab → download → import → rename, plus the Radarr v3 compat subset |
| 3 | [Importer from *arr](phase-3-migrate.md) | Read-only migration from the existing Radarr/Sonarr/Lidarr/Prowlarr/Bazarr/Seerr |
| 4 | [Series](phase-4-series.md) | TV including season packs, daily shows, anime; Forecast; Sonarr v3 compat |
| 5 | [Indexers](phase-5-indexers.md) | Full indexer manager, Cardigann, FlareSolverr, health/stats, Prowlarr v1 + feeds |
| 6 | [Requests, users, media servers](phase-6-requests.md) | Jellyfin + Plex first-class, requests/quotas/approvals, notifications, viewer mode, phone |
| 7 | [Subtitles](phase-7-subtitles.md) | Bazarr replacement |
| 8 | [Music](phase-8-music.md) | Lidarr replacement |
| 9 | [System and release polish](phase-9-polish.md) | Backups, logs, storm warnings complete, performance, accessibility audit, 1.0 |

Cross-cutting rules for every phase: CONTRIBUTING.md, "What every change keeps true" and "Definition of done".
