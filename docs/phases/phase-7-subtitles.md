# Phase 7 — Subtitles (Bazarr replacement)

**Goal:** wanted subtitles appear automatically and in sync.

**Reference screens:** the subtitle columns and badges on D2Series / D2Film, D2Activity (subtitles pipeline stage), D2Import (Bazarr profile mapping).

## Scope
- **Subtitle profiles:** languages, forced, hearing-impaired; assigned per quality profile or item.
- **Embedded-track detection** (ffprobe) counts towards "have".
- **Providers:** OpenSubtitles.com (API key + user login, download quota aware) first; a provider interface ready for more (Podnapisi, Addic7ed via Cardigann-like definitions).
- **Search triggers:** on import, scheduled for missing, manual from the item page.
- **Scoring:** hash match > release group > source/resolution > title. Minimum score per profile.
- **Sync:** ffsubsync (or alass) bundled in the image, run after download. Optional offset check.
- **Files:** sidecar naming `Name.en.srt`, `.forced`, `.hi`; upgrade when a better match appears.

## Checklist
- [x] Importing Salt in the Wiring triggers an English subtitle search → download → sync → `…en.srt` next to the video. Activity shows the Subtitles stage.
  — `TestSaltInTheWiringGetsEnglishSubtitles`: Undertow S02E03 is searched, grabbed and imported; the import queues the subtitle search; of three OpenSubtitles.com candidates (the httptest fake) the release group's own (score 85: group, source, resolution, title) beats the more downloaded HDTV one; one download is counted; the sync moves the cues −0.42 s and `Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].en.srt` lands next to the video; while alass works `/subtitles/activity` shows "Undertow · S02E03 · syncing en" (Activity's "04 Subtitles" stage); history and SSE (`subtitle.done`) follow. The real alass is checked by `TestRealTools` (CI) and `stayarrwhile check-tools` in the image: it lines a generated subtitle up with generated speech, +2003 ms for +2000 ms. e2e: Little Thunder fetched and synced, and the stage on Activity. Commits: 228148e, 2c71311, 4526545, 97ba6da.
- [x] Embedded English subs satisfy the profile, so no download happens.
  — `TestEmbeddedEnglishMeansNoDownload`: ffprobe reports an English subrip track, so English is "● have · embedded track"; neither the import nor the scheduled "Subtitle search" asks the provider anything, nothing is synced or written, and the file is probed once per version. `TestRealTools` (CI) has the real ffprobe read the English track from an MKV that ffmpeg muxed. e2e: Ferryman's English is "inside the file". Commits: 228148e, 4526545.
- [x] Provider quota exhaustion is shown as a health warning with its reset time.
  — `TestQuotaExhaustionIsAHealthWarning`: the provider answers 406 (the quota's own reply), System health shows "OpenSubtitles.com download quota used up · ▲ until 11:00", and the detail says when downloads resume. The provider records 0 left and the reset time, and a `health.changed` event goes to the notifier as a health warning. A search is queued for just after the reset; a manual download meanwhile answers 429 in plain words. After the reset the warning clears and the subtitle arrives. e2e: the warning on System and "Quota used up · until …" on the Connections card. Commits: 228148e, 2c71311, 4526545.
- [x] Sync failure keeps the unsynced file and reports it in Needs you.
  — `TestSyncFailureKeepsUnsyncedFile`: alass fails ("no audio stream found"); the subtitle is placed unsynced and unchanged, ▲ failed, and Activity · Needs you shows a "SUBTITLE KEPT UNSYNCED · ENGLISH" card with the reason (and System health counts it). "Try the sync again" syncs it (the unsynced copy goes to the recycle bin); "Find another subtitle" blocks it and fetches the next best; "Keep it unsynced" accepts it and clears the card. e2e: Undertow S01E04's card, kept. Commits: 228148e, 2c71311, 4526545.
- [x] Series/Film pages show subtitle state per file (● have, ○ wanted, ▲ failed).
  — Series: the Subs column per episode file ("● en ○ cy", "▲ en"; the word is in the tooltip and read to screen readers) and a Subtitles fact with counts; Film: a Subtitles section per language with detail, "Search subtitles now", "Choose a subtitle" (scored candidates) and "Try the sync again". `TestPerFileStatesAndUpgrade` covers the states through the API: a Welsh sidecar counts as have and is wanted again when removed, profiles per quality profile and per series, and an upgrade after 25 h replaces the score-10 download with the score-85 one (the old file goes to the recycle bin). e2e: Undertow's six episodes (five ● en, ▲ en on S01E04, ○ cy everywhere), axe at 1440 and 390 px. Commits: 2c71311, 4526545.

**Phase gate (21 Nov 2026):** `make ci` (`docker build -f deploy/ci.Dockerfile`) is green on 0136f59 with a clean tree: gen-check, lint (0 issues), `go test -race ./...` (with `TestRealTools` running the real ffmpeg 6.1.1 and alass 2.0.0, required by `STAYARR_REQUIRE_TOOLS=1`), the parser fuzz, the 10k budget, vitest 41/41, the build (28.3 MB binary), Playwright 24/24 (Chromium, axe at 1440 px and 390 px) and Storybook. Docker smoke on 0136f59: inside the image ffprobe 6.1.2 and alass 2.0.0 run, and `stayarrwhile check-tools` lines a generated subtitle up with generated speech (+2009 ms for +2000 ms, 0.75 s); the image runs non-root and healthy; the e2e suite against it passes 22 with 2 skipped (the 10k seed is local-only; the phase 7 flow needs the fake ffprobe/alass of the local server, so in Docker it is the real tools above); `memory.current` 61.6 MB afterwards; no ERROR lines.

**Sync tool:** alass, not ffsubsync. alass is one static binary (2.4 MB) built from crates.io (`cargo install alass-cli --version 2.0.0 --locked` in a rust:1.99-alpine stage, owner-approved). ffsubsync would add Python, numpy and pip packages (about 70 MB) that only come from PyPI. alass also handles splits such as ad breaks. Nothing uses cgo; the Go binary is still `CGO_ENABLED=0`.

**Image size (owner-approved "about 175 MB"):** the files in the image are 165 MiB (≈ 173 MB; phase 6: 37 MiB), and the compressed download is about 64 MB (phase 6: about 14 MB). Docker Desktop's size column shows 237 MB (phase 6: 54 MB) because it counts the unpacked files and the compressed layers together. The 165 MiB:
| Part | MiB |
|---|---|
| Alpine base, ca-certificates, tzdata | 15.0 |
| StayArrwhile binary | 26.9 |
| alass | 2.3 |
| ffmpeg and ffprobe with their own libraries (libavcodec 15, libavfilter 4.5, libavformat 2.6, …) | 24.5 |
| Encoders, decoders and hardware/display/sound libraries libavcodec, libavdevice and libavfilter link to (x265 18, SVT-AV1 7.5, aom 7.3, libjxl 3.7, libvpx 3.2, rav1e 2.2, x264 2.2, dav1d 1.7, SDL, PulseAudio, X11, Vulkan…) | 73.7 |
| Other shared libraries they need (glib 5.1, spirv-tools 4.8, libstdc++ 2.6, harfbuzz, fontconfig, …) | 22.9 |
No cheaper apk choice exists: Alpine has no ffprobe-only package; `ffmpeg` (ffmpeg + ffprobe) depends on every `ffmpeg-lib*` subpackage, and `ffmpeg-libavcodec` links all the encoders above; `ffmpeg4` ships no ffprobe. The only real trim is a minimal ffmpeg/ffprobe built from the official source tarball with just the demuxers and audio decoders StayArrwhile needs (likely about 10–15 MB instead of about 120 MiB). That needs a new download (ffmpeg.org) and a longer build, so it waits for the owner.

**Real OpenSubtitles.com (owner-approved, once, read-only):** `TestLiveOpenSubtitles` with the API key from `secrets.txt` (only a key; no account): the key was stored encrypted in a throwaway database (the row held no plain text), confirmed with `GET /infos/formats`, and one search returned 50 English candidates that parsed correctly. Two requests, no download, nothing counted against the quota. Afterwards the key is in none of the 1574 tracked files, nowhere in the git history and not in the test output; the throwaway database is gone. Downloading needs the account's username and password, which weren't given; with only a key, Settings · Connections says "Needs sign-in" and searches still work. No real subtitle was downloaded, the owner's media share was not touched, and Bazarr shows as "not found" on the owner's stack (its mapping is checked against the fixtures: `TestImportLinksFilesInPlace`, `TestCarriedEnglishOnly`, `TestCarriedPerItem`, and e2e phase 3 → 7).
