# Importer contract fixtures

API responses of each *arr version StayArrwhile imports from, one folder per
app and version. Tests serve them with `internal/migrate/migratetest` as
fake apps on `httptest` servers. **Tests never contact a real app.**

| Folder | Version | Shape notes |
|---|---|---|
| `radarr/v6` | 6.4 | The owner's version: no `customFormatScore` on files; `collection`, `keywords`, IMDb ratings. Its HD-1080p also allows Remux-1080p, so the clash with Sonarr's is suggested "keep separate". |
| `radarr/v5` | 5.14 | Design fixture: 412 films, 3 profiles, 23 custom formats. Passwords and keys masked (`********`) as current builds return them. |
| `radarr/v4` | 4.7 | One film's `movieFile` is left out of `/movie`; the importer reads `/moviefile?movieId=`. |
| `radarr/v3` | 3.2 | No `customFormatScore` or `minUpgradeFormatScore`; flat `ratings`; numeric colon format; passwords in clear. |
| `sonarr/v4` | 4.0 | Design fixture: 86 series, 2 profiles, `languages` on files, custom formats. |
| `sonarr/v3` | 3.0 | No custom formats, a `languageprofile` endpoint, `language` (single) on files. |
| `lidarr/v2`, `lidarr/v1` | 2.7, 1.4 | 57 / 2 artists; metadata profile "Standard" (albums, EPs, singles; studio and live). |
| `prowlarr/v1` | 1.28 | 5 indexers (2 Cardigann), FlareSolverr proxy; keys masked, so indexers read through Prowlarr's feeds. |
| `prowlarr/v2` | 2.7 | The owner's version: `capabilities`, `indexerUrls` and friends; keys masked. |
| `prowlarr/v1-legacy` | 1.10 | Keys in clear: indexers import directly with their own keys. |
| `bazarr/v1` | 1.4 | Language profile "English + Welsh" and which films and series use it. |
| `seerr/v2` | Seerr 2.7 | 4 users (the owner + Sam, Mia, Theo), quotas, 41 requests. |
| `seerr/v3` | Seerr 3.5 | The owner's version: block-list and streaming-region settings, avatar fields on users. |
| `seerr/overseerr-1`, `seerr/jellyseerr-2` | 1.33, 2.1 | Plex users / Jellyfin users. |

File names follow the request: the path after the API prefix with `/`
replaced by `_` (`config/naming` → `config_naming.json`). Per-item lists
live in a folder named after the endpoint (`episode/12.json` answers
`/api/v3/episode?seriesId=12`). Seerr's `user` and `request` are stored as
one array and paged by the fake. `disk.txt` lists the files that stand in for
the owner's disk (everything except the films whose files are gone).

`plans/*.golden.json` are the plan builder's snapshots
(`go test ./internal/migrate -run TestPlanSnapshots -update` rewrites them;
review the diff).

The fixtures are generated: `go run ./internal/migrate/fixturegen`. Shapes
follow the Servarr OpenAPI documents (Radarr, Sonarr, Lidarr, Prowlarr
`develop` branches) and Bazarr's and Seerr's own APIs. All titles and people
are invented (see `docs/design/fixtures.md`). The owner's versions (Radarr 6.4, Sonarr 4.0, Prowlarr 2.7, Seerr 3.5) were
checked against their real responses, comparing field names only (no values
leave their machine): every field the importer reads is present, and the
fixtures carry the fields those versions add.
