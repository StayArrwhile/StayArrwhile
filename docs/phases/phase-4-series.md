# Phase 4 — Series

**Goal:** the Sonarr replacement, plus the Forecast.

**Reference screens:** D2Series, D2Forecast, D2Overview (forecast and rails), D2Activity.

## Scope
- **Metadata:** TMDB TV (seasons, episodes, air dates and times in the network's time zone, episode groups for anime ordering), alternative titles.
- **Series types:** standard, daily (air-date naming and search), anime (absolute numbering plus a scene/absolute mapping table).
- **Monitoring options:** all, future, missing, first season, latest season, none. New seasons follow `monitor_new`.
- **Search strategy:**
  - season pack when ≥50% of a season is missing, otherwise per episode
  - multi-episode files
  - specials (season 0) off by default
- **Import:** episodes, multi-episode files, season packs split into episodes, renaming templates (season folders, the series year).
- **Forecast:** 7-day lanes (series, films, music), "aired" states, iCal feed (`/feeds/calendar.ics?apikey=`).
- **Storm warnings, first rules:** season pack preferred while the season is airing, and 4K unlikely on day one (films).
- **Compat:** Sonarr v3 subset: `series`, `series/lookup`, `episode`, `episodefile`, `calendar`, `queue`, `history`, `wanted/missing`, `command`, `qualityprofile`, `customformat`, `rootfolder`, `tag`, `config/naming`, `system/status`, `release`.

## Checklist
- [x] Parser TV corpus covers multi-episode, daily, anime absolute, season packs, multi-season packs, specials and proper/repack. Everything passes.
  — `testdata/parser/tv.jsonl` has 45 TV cases (the corpus only grew): multi-episode (E06-E08, E06E07E08, E05-06), daily (2026.11.19, 2026-11-17, spaces and underscores), anime absolute (fansub groups, ranges, v2, three digits), season packs (S01, Season 1, COMPLETE), multi-season packs (S01-S03, S01-03), specials (S00E01, 0x02) and PROPER/REPACK/REPACK2/REAL. `TestTVCorpusCoverage` fails if any of the seven categories has no case; every case passes. Commit: ce3be0e.
- [x] Scenario: Undertow S2E5 airs at 21:00 → RSS picks up the release after the delay profile → grabbed → imported as `Undertow (2025)/Season 02/Undertow - S02E05 - Low Water [WEBDL-1080p].mkv`.
  — `TestUndertowAirsGrabbedImported` on the fixture clock: Undertow added from TMDB (monitor future, Fridays 21:00 London) with a 30-minute torrent delay. At 21:10 RSS sees the release and holds it; at 21:40 the next RSS sync grabs it to qBittorrent (`stayarr-tv`), and the poll imports it by hardlink to exactly `Undertow (2025)/Season 02/Undertow - S02E05 - Low Water [WEBDL-1080p].mkv`, with per-episode history. Commit: f2bfe21.
- [x] A season pack grab imports each episode file to the right episode. Extras and samples are ignored.
  — `TestSeasonPackImport`: season 1 is 6 of 6 missing, so one season search runs and the pack beats a single episode. Each of the 6 episode files is renamed onto its own episode under `Season 01` (with E03's subtitle); the `Sample/` file, the `Extras/` featurette and the .nfo are not imported; all 6 episodes are on disk with 6 import history rows. Commit: f2bfe21.
- [x] Daily and anime fixtures import with the correct numbering.
  — `TestDailyAndAnimeImport`: The Evening Tide (daily) imports a dated release as `Season 2026/The Evening Tide - 2026-11-19 - Gale Warning`. Kite Runner Hana (anime) is numbered from TMDB's absolute episode group (S2E7 = 19); a SubsPlease "- 19" release imports to `Season 02/Kite Runner Hana - S02E07 - 019 - Episode 7`, and the scene title "Tako Hashiri Hana" maps absolute 20 to S2E8. Commit: f2bfe21.
- [x] Forecast shows the next 7 days across all three lanes. The iCal feed validates.
  — `TestForecastAndICal` checks 7 days in the owner's zone with series, films and music lanes (music says it arrives in phase 8), the fixture items with times and states, warnings per day and the next week. `/feeds/calendar.ics?apikey=` returns `text/calendar` that passes `forecast.ValidateICal` (RFC 5545: CRLF, 75-octet folding, escaping, required properties, UTC times, unique UIDs); a missing key is refused. The D2Forecast screen shows and copies the feed address, and the e2e fetches it. Commits: 3edda84, d2bc0ba.
- [x] Storm warnings appear with working one-click fixes (temporary profile override; episodes-then-pack).
  — `TestStormWarningFixes`: for Halcyon Road (4K unlikely on day one) the fix is a temporary profile override allowing 1080p, which the decision engine then accepts (the films lane shows "✓ 1080p first, upgrade later"); undo puts the profile back. For Eleven Bells (pack preferred while airing) the fix is episodes-then-pack, and the next RSS sync grabs the premiere; "keep waiting" dismisses. The e2e fixes and undoes a warning on the Forecast screen. Commits: 3edda84, d2bc0ba.
- [x] LunaSea or nzb360 (or a compat contract test using their requests) lists series, calendar and queue correctly.
  — Compat contract test: `TestSonarrCompatLunaSea` replays the requests LunaSea makes (`testdata/compat/sonarr/lunasea.json`, taken from its Sonarr API client: `/api/v3/` with `?apikey=`) and checks every field and enum it parses. The series list, the calendar ("Undertow 2x5 Low Water; Undertow 2x6 Fog Bell", each with its series) and the queue (with series and episode) are correct; the same paths answer under `/sonarr`. Commit: efbe89e.
- [x] Series and Forecast match the reference screens.
  — D2Series (grid, filters, detail with seasons, episodes, manual search and edit), D2Forecast (three lanes, warnings with fix and undo, the feed) and the Overview forecast and rails are built from the design-system primitives with tokens; every state has a symbol and a word. Playwright runs series end to end, the Forecast, axe-core on each route and the 390 px layout (15/15). Checked in the browser at 1440 px and 390 px. Deliberate differences are in DESIGN-DEVIATIONS.md. Commit: d2bc0ba.

**Phase gate (20 Nov 2026):** `make ci` (`docker build -f deploy/ci.Dockerfile`) is green on the content of da783e0: gen-check, lint (0 issues), `go test -race ./...`, the parser fuzz, the 10k budget, vitest 35/35, the build (18.7 MB binary), Playwright 15/15 and Storybook. Docker smoke: the image (42.7 MB, non-root, healthy) runs the e2e suite with 14 passing and 1 skipped (the 10k test seeds the database directly), on the fixture clock (`STAYARR_DEV=1`, `STAYARR_FAKE_NOW`); idle `memory.current` was 41.4 MB afterwards. The smoke found a test-order dependence: on a fresh server the phase 3 import replaces the unused HD-1080p profile with the fixture Radarr one, whose "No-RlsGroup" format rejects nearly every title, so the phase 4 e2e now picks the "Any" profile (da783e0). **8 of 8 ticked.**
