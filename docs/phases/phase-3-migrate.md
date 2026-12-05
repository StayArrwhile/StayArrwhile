# Phase 3 — Import from the existing *arr stack

**Goal:** the owner moves in one sitting, without risk. This comes early so the rest of the build is tested against the real library.

**Reference screens:** D2Setup step 4 ("Bring your library"), D2Import.

## Scope
- **Discovery:** the owner enters host and API key per app, or pastes a URL. Probe `system/status` for Sonarr v3/v4, Radarr v3–v5, Lidarr v1/v2, Prowlarr v1, Bazarr and Seerr/Overseerr/Jellyseerr.
- **Read-only fetch** of:
  - library items, files (paths, quality, release group), monitored state, tags
  - quality profiles, custom formats and scores, quality definitions, delay profiles, naming, root folders
  - indexers (from Prowlarr with secrets, or from each app), download clients, remote path mappings
  - Bazarr language profiles; Seerr users, requests and quotas
- **Plan:** build a migration plan with mappings (profiles, folders, users) and **conflicts**. Fixture conflicts:
  - duplicate profile names across apps (merge or keep separate)
  - a metadata profile with no equivalent (map)
  - films pointing at missing files (import as missing / skip)
  - a Bazarr profile mapping
- **Dry run:** show counts and changes; nothing is written until confirmed.
- **Run:** a resumable job that writes progress to `migrate_runs`, links existing files in place (no moving, no renaming), and queues a metadata refresh afterwards.
- **Report:** what came over, what was skipped and why, and a downloadable JSON report.

## How it is built (decisions)
- **Read-only by construction.** `internal/migrate` talks to the old apps through a transport that refuses any method but GET before a request leaves the process. API keys go in headers, never in URLs. The rate is 20 requests a second per app.
- **Scan → snapshot → plan.** A scan probes each app's status endpoint, then stores every response it needs, raw, as a gzip snapshot on the `migrate_runs` row. Secret values in those responses (indexer keys, client passwords) go to the secrets store first and are replaced by `secret:<ref>`. `BuildPlan(snapshot, local state, decisions, Stat-only FS)` is a pure function. The dry run is that plan on screen, rebuilt on every read, so it always reflects today's library and disk. Starting the import rebuilds it from the same snapshot and the confirmed decisions.
- **Missing apps are "not found".** Nothing answering at an address is a status, not an error. The plan, readout, conflicts and summary only cover the apps that answered. The owner's stack has no Lidarr or Bazarr (`TestMissingAppsAreNotFound`).
- **Resumable run.** The import is one job (`migrate_run`, pool `migrate`, one at a time). Each item is written in the same transaction as its ledger row in `migrate_items`, keyed by app URL, kind and the item's id in the old app. A killed run is re-queued at start-up and skips everything already in the ledger. A second import of the same stack changes nothing.
- **Files are linked in place.** Films get `media_files` rows for the paths the old app reports, mapped through the root folder answers. The importer only calls `Stat`, never opens, moves or renames a file. A root folder StayArrwhile can't see blocks the start (films need their files), with the Docker mount as the fix.
- **Prowlarr hides keys.** Current Servarr builds return `********` for passwords and keys. Those indexers come over as Torznab/Newznab feeds through Prowlarr (`http://prowlarr:9696/<id>/api` with the Prowlarr key), which works while Prowlarr runs. Old builds that return keys import directly. Download clients with hidden passwords come over switched off, with "enter it under Connections".
- **Profiles.** Radarr's become film profiles (an unused StayArrwhile profile of the same name, such as a default, takes the imported settings). A Sonarr profile with Radarr's name is a question: merge or keep separate. One with identical qualities and cutoff under another name is combined automatically ("● SAME QUALITIES"). Sonarr's qualities are matched by name (it numbers them differently). Custom-format scores follow formats by name.
- **After the import** a metadata refresh is queued when a TMDB key is set. Otherwise the report says to add one.

### Data with no home yet
Series, artists, Bazarr language profiles and Seerr users, quotas and requests have no tables until phases 4–8. They are **counted in the plan, and carried, not dropped**. At import, each record is stored whole in `migrate_items` with outcome `carried`, along with what the plan decided for it, and its phase reads the rows with `ListCarriedItems` and sets `consumed_at`.

| Kind (`migrate_items.kind`) | Carried for | Payload |
|---|---|---|
| `series` | Phase 4 | Sonarr series, its episodes and episode files, the local path, the target quality profile, tags, how many files were found on disk |
| `custom_format`, `quality_definitions`, `delay_profile`, `naming` (Sonarr) | Phase 4 | Sonarr-only formats (Sonarr's source values differ from Radarr's), sizes, delay profiles, naming including daily/anime |
| `indexer_proxy` | Phase 5 | FlareSolverr and which indexers use it |
| `user`, `request`, `seerr_settings` | Phase 6 | Seerr user (sign-in kind, permissions, quota), whether it maps to the owner, suggested role; each request; default quotas |
| `subtitle_profile`, `subtitle_assignments` | Phase 7 | Bazarr profile, languages and the owner's choice (map or first language only); which films and series used it |
| `artist`, `metadata_profile`, `music_profile` | Phase 8 | Lidarr artist with albums and track files; metadata profile with its mapped preset (Albums only / Albums + EPs / Everything); quality profile |
| `download_client` (other kinds) | Later | NZBGet, Transmission and the like, until those clients exist |

Quality profiles from Sonarr are created now, because the merge question belongs to them. A merged profile serves films now and series in phase 4; a Sonarr-only one is created with kind `tv`.

## Checklist
- [x] Contract fixtures exist for each supported *arr version (`testdata/migrate/`). The plan builder passes snapshot tests.
  — 17 version sets in `testdata/migrate/` (Radarr v3–v6, Sonarr v3–v4, Lidarr v1–v2, Prowlarr v1, v1-legacy and v2, Bazarr, Seerr v2–v3, Overseerr, Jellyseerr), generated by `internal/migrate/fixturegen` from the Servarr OpenAPI shapes. The owner's versions (Radarr 6.4, Sonarr 4.0, Prowlarr 2.7, Seerr 3.5) were checked against their real responses, field names only. `TestPlanSnapshots` pins five plans (primary, primary with every alternative, older, mixed, owner versions) in `plans/*.golden.json`. Commits: 8159695, ab8d156.
- [x] The importer makes only GET requests to the old apps. A test fails if any other method is used.
  — The client's transport refuses any method but GET before it leaves the process. `TestOnlyGET` scans every fixture set (≥300 requests): the fake apps record only GETs, and POST, PUT, PATCH, DELETE, HEAD and OPTIONS are refused locally and never reach the server. `TestImportLinksFilesInPlace` also checks the fakes saw only GET during a full import, and the report's safety readout counts writes (0). Commit: 8159695.
- [x] With the fixture data (412 films / 86 series / 57 artists / 5 indexers / 23 CFs / 3 users / 41 requests), the plan and its counts match the D2Import screen.
  — `TestMatchesD2Import` checks the six app cards (big numbers and holdings), the seven readout tiles, the four conflicts with suggested answers and both result texts each, the profile rows (318 / 77 / 82 / 9 / 12 / 57), root folders and every summary row, then the summary after the alternatives (409 films, 4 profiles, albums only, English). The phase 3 e2e checks the same numbers on screen. Deliberate differences are in DESIGN-DEVIATIONS.md. Commits: 8159695, a0c66dd.
- [x] Every conflict has a decision control. Changing one updates the summary live.
  — Each conflict has a pressed/unpressed button group (suggested option first). A choice shows at once, and the server rebuilds the plan, so the summary, results and dial follow. There is also "Accept suggestions" / "Reset", and root folders take an editable local path. The e2e flips "Keep separate" and "Merge into one" and checks the summary text and `aria-pressed`, with axe on every state. Checked in the browser at 1440 px and 390 px. Commit: a0c66dd.
- [x] Interrupting the run (kill -9) and restarting resumes without duplicates.
  — `TestImportResumesAfterKill` starts the server as a child process, imports the design fixture, kills it mid-films (SIGKILL on Linux, TerminateProcess on Windows; locally after 61 of 412), restarts it, and the re-queued job finishes: 412 films, 409 files, no duplicate paths or TMDB ids, 86 carried series. A second import of the same stack changes nothing (`TestImportLinksFilesInPlace`). The fix for a race found on the way: the run is marked queued before its job exists. Green under `-race` in `make ci`. Commits: 8159695, 6bae54f.
- [x] Files are linked in place. No file on disk is moved, renamed or touched (verified by checksums/mtimes in an integration test).
  — `TestImportLinksFilesInPlace` builds the fixture disk (1,662 files), records a SHA-256, size and mtime for each, imports, and finds the same files with the same bytes and mtimes, and nothing added. Each linked `media_files` path is one of those files. The importer only calls `Stat`. Commit: 8159695.
- [x] Secrets from the old apps are re-encrypted and never logged.
  — Keys typed in are stored through the secrets store (shown as their last 4). Keys found in old apps' responses are moved into it before the snapshot is saved, and Seerr's own key is dropped (`TestSecretsLeaveTheSnapshot`). `TestImportSecretsStayEncrypted` imports from the legacy fixtures (keys in clear) and finds none of the 11 secrets in the logs, the API responses or the raw database and WAL bytes; the imported indexer's key decrypts to the old value. The real dry run's leak check found no key in the log, plan or report. `secrets.txt` is git- and docker-ignored. Commits: 8159695, 6bae54f.
- [x] A real-world dry run against the owner's stack completes. The owner reviews the report before the real run.
  — The dry run completed on 20 Nov 2026 (read-only, 31 s; keys from the owner, stored encrypted in a scratch instance; no key in the log, plan or report). Radarr 6.4 had 582 films, 528 with files found on `//nas/share` and 54 already wanted. Sonarr 4.0 had 41 series, 1,563 of 1,563 episode files found. Prowlarr 2.7 had 3 indexers, read through Prowlarr's feeds because it hides their keys, plus FlareSolverr. Seerr 3.5 had 1 user besides the owner and 437 requests. Lidarr and Bazarr were not found. Six same-name profiles differ, so the suggestion is "keep separate" with the differences named. The owner reviewed the dry run in the import screen and said to run the real import.
  — Real import, 20 Nov 2026: the reviewed run (same snapshot, suggested answers) went into that instance, moved to the git-ignored `.dev/real-import` with its automatic searches paused. It finished in about a second with 0 failures: 582 films imported (528 linked in place), 12 profiles, 3 indexers (through Prowlarr), 1 download client; 41 series, 2 users and 437 requests kept for their phases. 124 reads from the old apps (all during the scan), 0 writes. The 2,229 files under the owner's Movies and TV roots had the same sizes and mtimes before and after (0 changed, 0 gone, 0 added). None of the 4 API keys appear in the log, the report or the raw database.

**Phase gate (20 Nov 2026):** `make ci` (`docker build -f deploy/ci.Dockerfile`) is green at 91c03e0: gen-check, lint, `go test -race ./...` (including the kill -9 resume test), the 1M-title fuzz, the 10k budget, vitest 32/32, the build, Playwright 12/12 and Storybook. Docker smoke: the image (41.2 MB, non-root, healthy) runs the e2e suite with 11 passing and 1 skipped (the 10k test seeds the database directly). The fixture *arr stack runs on the host (`fakes --arr-disk` writes the library into the folder mounted at `/media`), so its folders are the same paths in the container. The 412-film import took 9 s, and idle `memory.current` was 31.1 MB afterwards. Run the e2e from PowerShell, or set `MSYS2_ENV_CONV_EXCL`, because Git Bash rewrites `/media/...` env values. **8 of 8 ticked.**
