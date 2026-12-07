# Design deviations

Where the build differs on purpose from the reference screens in `docs/design/reference/`, and why. Phase 9 reviews all 21 screens against this list.

## Phase 1

| Screen | Mockup | Build | Why |
|---|---|---|---|
| All (sidebar) | System group varies between mockups (Import, Phone view links) | Library · Automation · System, where System is Indexers, Profiles, Settings, System | DESIGN-SYSTEM §6 consistency rules. Import is reached from Overview and setup; the phone view is the real phone layout. |
| All (command bar) | `⌘K` | `⌘K` on Apple devices, `Ctrl K` elsewhere | Windows and Linux users press Ctrl+K. |
| All (wordmark) | Brass "Arr" | "Arr" and the logo use a fixed house brass (`--brass-house`) even when another accent is chosen | The naming rule (CONTRIBUTING.md): "Arr" is brass. |
| D2General · Security | "Send anonymous crash reports" switch | Removed | Golden rule: no telemetry. |
| D2General · Server | Port and bind address are always editable | Disabled with "Set by STAYARR_PORT…" when an environment variable pins them | An edit that env would silently override is misleading. |
| D2General · Scheduler | Six jobs; "Run now" named "Run X now" | Seven: adds **Self-test** (manual), which exercises the job runner and SSE through any reverse proxy. Button name is "Run now: X" | The self-test is the phase 1 demo job. WCAG 2.5.3: the accessible name must contain the visible text "Run now". |
| D2General · Interface | Example line uses fixture date | Shows the time format and the server's time zone | Real data. |
| D2Setup · step 1 | Welcome title at 92 px | Up to 72 px | At 1440 px the 92 px wordmark ran under the owner form. |
| D2Setup · step 1 | Jellyfin and Plex owner sign-in selectable | Shown but unavailable, with a note | Media-server sign-in is phase 6. |
| D2Setup · steps 2–4 | Connected servers, clients, six discovered *arr apps | "Not connected" cards that name the phase that builds them; "Start fresh" works | Phases 2, 3 and 6 build these. |
| D2Setup · step 6 | 5/5, "Fair", servers and clients connected | Honest readings (2/5 in phase 1); "Open an empty library" | Real state. "Review the import" arrives with phase 3. |
| D2Setup · step 5 | Folders always "Writable" | Each folder is checked; missing ones show the problem and a "Create missing folders" button | Plain-words errors with a next step. |
| D2Empty | Stats show "Jellyfin · Plex" and "2 ready" clients; card 03 "Scan kept" | "none yet"; card 03 "Not scanned · arrives in phase 3" | Real state; there is no scan before phase 3. |
| D2Empty · Instruments | Disk gauge 1.8 TB (fixture) | Real free space of `STAYARR_MEDIA`, or "▲ not mounted" | Real data. |
| D2Empty · Forecast | Fixed days | The next 7 days from the server clock, in a keyboard-scrollable region | axe `scrollable-region-focusable` at 390 px. |
| Sign-in page | No reference | Hero with sun and a glass form, from D2Setup | A screen was needed. |
| Phone | D2Phone is the household view (phase 6) | Phase 1 adds the bottom tabs (Home, Ask, Requests, Coming up) and a menu drawer to every page under 640 px | Phase 1 scope: "phone bottom tabs". |

## Phase 2

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Films · chips | All, On disk, Downloading, Wanted, Requested, Failed | All, On disk, Downloading, Wanted, Upcoming, Unmonitored | Requests arrive in phase 6. Failed grabs and blocked imports surface in Activity's "Needs you", where they can be fixed. |
| D2Films · filters | Quality and Genre selects | Title filter and Profile select (sort as drawn) | The API filters by state, profile and title; quality and genre filters arrive with the phase 9 library polish. |
| D2Films · loading | 12 cards, skeletons and "Load more" | Virtualised grid (and table) that fetches the pages covering the viewport | 10,000 films must scroll smoothly (checklist); "Load more" is unnecessary. |
| D2Films / D2Film · tags | "✓ ON DISK", "! WANTED" | "● ON DISK", "▲ WANTED", "○ UPCOMING", "◐ 62%" | DESIGN-SYSTEM §1 status symbols. |
| D2Film · instruments | Score dial with "next automatic retry" | Score dial with "available"; on-disk and downloading films show the file or download dial instead | Retries follow the Missing search schedule (Settings · General), not a per-film timer. |
| D2Film · release table | Reasons start "✕ Rejected —" / "◷ Held by delay profile" | Every reason is listed: "✕ Rejected — …" (permanent) or "◷ Held — …" (may clear); "Override" grabs a rejected release, except one for another film | Manual search must explain every rejection (checklist). |
| D2Search | Scope buttons (Everything, Films, Series, Music, Commands) | Type ">" for commands only; results are films (library + TMDB) and actions | Series and music search arrive in phases 4 and 8. |
| D2Search · add | Monitor select | "Monitor this film" switch, plus "Search for it as soon as it is added" | Films have one monitoring choice. |
| D2Profiles · ladder | Drag handles | ↑ ↓ buttons per row | Keyboard-accessible reordering without a drag library. |
| D2Profiles · formats | Read-only list | Scores editable inline, Edit/Delete per format, "New format" and "Import JSON" (TRaSH / Radarr shape) | Custom formats are managed here until Recyclarr or the importer fills them. |
| D2Profiles | — | Language select and "New profile" | DECISION-ENGINE §3 profiles have a language. |
| D2Activity · pipeline | 04 Subtitles | 04 Needs you | Subtitles arrive in phase 7. |
| D2Activity · queue | "Pause all" | Pause/Resume per item | Clients pause per download; a global pause arrives with phase 9. |
| D2Activity · Needs you | Request approvals | Blocked imports only | Requests arrive in phase 6. |
| D2Settings · naming | Series, Films, Music | Series and Films; Films get switches plus a free pattern field and token chips | Music is phase 8. |
| D2Settings · import | Hardlinks, recycle bin, permissions | Adds free-space floor, sample size, propers and repacks, minimum seeders, usenet retention, burned-in subtitles and extra files | Phase 2 import and decision settings. |
| D2Connections | Media servers, clients, mappings, add-connection picker | Download clients and remote path mappings; media servers noted for phase 6; "Add qBittorrent" / "Add SABnzbd" buttons | Phase 2 scope: download clients only. |
| Settings · Indexers | D2Indexers (phase 5) | A basic Newznab/Torznab list with add, edit and test | Films need somewhere to search before the full manager in phase 5. |
| D2General · Metadata | — | TMDB API key field (checked, stored encrypted, shown as ••••last4) | The owner supplies the key (PRODUCT.md). |

## Phase 3

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Import · before a scan | Opens on a finished scan | A "Where your apps run" form first: host, an address and API key per app, "Look for my apps" (status checks only) and "Scan and plan a dry run" | The owner enters host and keys (phase scope). Keys are stored encrypted and shown as their last four characters. |
| D2Import · app cards | Six "● CONNECTED" cards | Each card shows its real state: "○ Not found" (with "nothing to bring over"), "▲ Needs API key" or "▲ Wrong app" with a link to fix it, or "✕ Problem" | The owner's stack has no Lidarr or Bazarr; missing apps are not errors. |
| D2Import · header | "SCAN 00:14 · 6 OF 6 ANSWERED" | Real scan time and answered/configured counts | Real data. |
| D2Import · conflicts | Always four | As many as the scan finds (a "3 films point at files…" conflict needs the films' folder to be visible); the dial counts "decided / found" | Conflicts come from the data. |
| D2Import · profile mapping | Combined UHD profile named "Ultra-HD 2160p" | The combined profile keeps the Radarr name ("UHD-2160p"); Lidarr quality profiles get rows ("○ Kept for phase 8"); the meta line counts them ("· 1 music") | No invented names; every profile the scan found is accounted for. |
| D2Import · root folders | "StayArrwhile root" text and a "Jellyfin · Plex library" column; always "● SAME PATH" | An editable "Where StayArrwhile sees it" path per folder with "Check these folders"; statuses "● Same path", "● Mapped" or "▲ Not found here"; no media-server column | Docker mounts can differ; media servers are phase 6. |
| D2Import · indexers & clients | Only a summary line | A table: each indexer (direct or "◐ Via Prowlarr" when Prowlarr hides its key), FlareSolverr ("○ Kept for phase 5"), download clients (hidden passwords: "▲ Needs password") and path mappings | Current Servarr builds hide secrets; the owner sees what still needs a key. |
| D2Import · summary | "Media server libraries 3"; "FlareSolverr linked"; series "episodes matched by path" | No media-server row (phase 6); a "Download clients" row; "FlareSolverr kept for phase 5"; "N of M episode files matched by path"; carried rows add "arrives in phase N" | Honest about what lands now and what is kept for later phases. |
| D2Import · start | "Start import" link | A button; when a films folder isn't visible it is unavailable and the reason and fix are shown above it | The import links files in place, so it needs them. |
| D2Import · run and report | No reference | A progress view (dial, segments, current step) and a report: totals by kind (imported / merged / kept for later / skipped / failed), next steps, skipped items with reasons, "Download report (JSON)" | Phase scope: resumable run and report. |
| D2Setup · step 4 | "● Scan found 6 apps on 192.0.2.20" | The last scan's real state ("○ Not scanned yet" → "Find my apps"; then the found apps and "Review the import") | Real state. |
| D2Setup · step 6 | "Review the import" beside "Open an empty library" | As drawn, plus "✓ Library imported" with "Finish & open StayArrwhile" after an import | The wizard finishes with the "import" choice. |
| All tables | — | The horizontal-scroll wrapper of every data table is a focusable, labelled region | axe `scrollable-region-focusable` at 390 px. |

## Phase 4

| Screen | Mockup | Build | Why |
|---|---|---|---|
| Series (grid) | No reference | Built like D2Films: poster grid, status chips (All, On disk, Downloading, Missing, Upcoming, Unmonitored), title/profile filters, sort; posters tagged "● ON DISK", "▲ N MISSING", "◐ 62%", "○ UPCOMING" | A list screen was needed; it follows the Films pattern. |
| D2Series · hero | "Play S2E3 on Jellyfin" | Not shown | Play hands off to Jellyfin or Plex, connected in phase 6. |
| D2Series · facts | Subtitles, Requested | Season packs, Type (with any temporary profile override) | Subtitles arrive in phase 7 and requests in phase 6; the pack rule and series type drive what gets grabbed. |
| D2Series · episodes | "✓ ON DISK", "· UNAIRED", "↓ 62% · ETA" | "● On disk", "○ Unaired", "◐ 62% · ETA 00:48" (segmented bar under it); "◷ Auto-grab armed", "▲ Wanted", "○ Not monitored"; anime rows show the absolute number | DESIGN-SYSTEM §1 status symbols; anime numbering must be visible. |
| D2Series · Subs column | Languages | "—" | Subtitles are phase 7. |
| D2Series · Manual search | Button only | Opens the interactive search (the Film page's release table) for the season; each episode's search button searches that episode | The same manual search as films, with every rejection reason. |
| D2Series · Edit | No reference | A dialog: monitored, profile, series type, season packs, air time and zone, new seasons, season folders, specials; per-season monitor switches; "Monitor episodes" options (all, future, missing, existing, first/latest season, none); remove | Phase scope: monitoring options, series types and the season-pack rule must be editable. |
| D2Forecast · lanes | "↓" for downloading | "◐ 62% · eta 00:48"; "▲ aired · wanted" for aired episodes without a file; daily shows show "#231" rather than S/E | DESIGN-SYSTEM §1 symbols; daily shows go by date. |
| D2Forecast · Music lane | Albums | "Music arrives in phase 8" until then | Music is phase 8; the lane is in place. |
| D2Forecast · storm cards | "Mia's request…", "requested by" fact | The body names the profile; facts are profile, upgrades and "if unchanged" | Requests arrive in phase 6. |
| D2Forecast · secondary choice | Leaves the card open | Records "○ KEPT AS IT IS" with the reason and an Undo | Both choices are decisions the owner makes; both can be undone. |
| D2Forecast · iCal | Not drawn | "Calendar feed (iCal)" next to the storm warnings: shows the address (with the API key) and copies it | Phase scope: iCal feed. |
| D2Forecast · advisories | Three examples | Indexers resting before something airs, and films whose digital release day is coming | The first two advisory kinds; more arrive with phase 9's storm rules. |
| D2Overview | Viewer-mode toggle, Requests rail, "Play on Jellyfin" | Not shown | Viewer mode, requests and media servers are phase 6. |
| D2Overview · hero | Always a download | The download landing soonest; else tonight's armed episode; else "Calm seas" | Real state. |
| D2Overview · barometer | 991 mb, "550 of 555" | Monitored titles on disk against those wanted (released films, aired episodes), shown as 950–1000 mb | Real data. |
| D2Overview · Wanted rail | "! WANTED", "! S1E6" | "▲ WANTED", "▲ S1E6" with "N episodes wanted" | DESIGN-SYSTEM §1 symbols. |
| ⌘K | Films only (phase 2) | Series in the library and from TMDB, with an add preview (profile, folder, monitor option, search now) | Phase 4 scope. |
| D2Settings · naming | One series pattern | Series tab with Standard, Daily, Anime and Multi-episode previews; daily and anime patterns, multi-episode style, rename and dots switches | Series import (phase 4) names daily and anime episodes their own way. |
| Settings · Indexers / Connections | — | "Series categories" per indexer (5000 by default); "Series category" per client (stayarr-tv) | Series search TV categories and are filed in their own client category (fixtures). |

## Phase 5

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Indexers · status pills | "✓ HEALTHY", "— DISABLED", "▲ RATE-LIMITED · 14:20", "✕ LOGIN EXPIRED" | "● Healthy", "○ Disabled", "▲ Rate limited · retry 14:20", "▲ Resting · retry 14:20", "▲ Challenge · retry 14:20", "▲ Slow", "▲ Limit reached · 14:20", "✕ Login expired", "✕ Captcha · needs you", "✕ API key refused" | DESIGN-SYSTEM §1 symbols; the checklist's wording; every back-off reason gets its own words. |
| D2Indexers · names | Plain text | The name is a button that opens the edit dialog (address, sign-in, categories, priority, seeders, queries and grabs an hour, results kept a search, RSS interval, FlareSolverr, use) | The reference has no way to change an indexer; these settings are phase scope. |
| D2Indexers · add panel | Type, name, API URL, API key | As drawn; "Cardigann definition" swaps URL and key for a definition picker, the site address and the definition's own settings (username, password, cookie, sort…) | Phase scope: Cardigann definitions. |
| D2Indexers · test results | "✓ 208 ms", "▲ 2.3 s", "▲ 429", "✕ login", "— off" | As drawn, plus "✕ failed" for other errors; the button's tooltip and a status line carry the full message | Errors in plain words. |
| D2Indexers · online count | Rate-limited Breakwater counts as online | Same: rate-limited and at-limit indexers are online (resting); sign-in problems, errors and challenges are not | Matches the reference's arithmetic ("4 of 5 online · Breakwater rate-limited" with Pier off). |
| D2Indexers · storm card | "It allows 100 calls a day…", "100 of 100 calls used" | Real numbers: calls in the last 24 hours split into RSS and searches, the hourly limit if one is set, the retry time; the fix is "Sync every N min" (the next step above the current RSS interval) with Undo. With nothing rate-limited, a calm "● NO STORM" card | An indexer's daily allowance isn't known unless the owner sets a limit; the card must not invent one. |
| D2Indexers · FlareSolverr | "Average solve 1.6 s · ▲ adds most of Lighthouse's 2.1 s"; always "✓ RUNNING" | Average solve with solved/failed counts; "● Running", "▲ Last solve failed", "✕ Unreachable" (after a failed test) or "○ Not set up" with an explanation and a link to Settings · Indexers | Real state; the share of a response a solve takes isn't measured per request. |
| D2Indexers · download clients | "✓ CONNECTED", fixed speeds | "● Connected" / "○ Off", active and queued downloads and speed from the queue; the routing line names the real clients | DESIGN-SYSTEM §1 symbols; real data. |
| D2System | Health checks, jobs, dials, backups, logs, about | Health checks only: one row per indexer that needs attention (rate-limited, resting, sign-in, at its limit) with "Open indexers", an "Indexers" summary row, and FlareSolverr; a note says the rest arrives in phase 9 | Phase 5 scope: "the indexer health items on D2System". |
| Settings · Indexers | No reference | Search timeout, FlareSolverr address/timeout/session, Cardigann definitions (folder, reload, files that couldn't be used) and the feeds other apps can add (Torznab, Newznab, mixed, Prowlarr API), each with Copy | The phase 2 basic list moved to the Indexers screen; these settings needed a home. |
| D2General · Scheduler | Six jobs | Adds "Indexer health" (every 15 min): re-tests indexers whose back-off ended | The Indexers screen's "checked every 15 min". |
| D2Forecast · advisories | "Open indexers" | Links to /indexers (was Settings · Indexers in phase 4) | The Indexers screen now exists. |

## Phase 6

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Requests · awaiting approval | One pending card (Saltmarsh) with typical size, folder and disk free | Up to four pending cards; each has the profile select (the asker's allowed profiles, their default first), an optional note shown to the asker, Approve and search / Decline, then Undo. Facts: quota, kind, certificate, where it came from (asked here, Plex watchlist, Seerr) and the asker's history | Phase scope: approve or decline with an optional note. Size and folder aren't known until the title is added. |
| D2Requests · status words | "? PENDING", "● APPROVED", "↻ SEARCHING", "… WAITING", "✓ AVAILABLE", "✕ DECLINED" | As drawn, plus "✕ FAILED" (removed from the library, or couldn't be added) | The phase's states include failed. |
| D2Requests · "Invite user" | A button | A dialog: a StayArrwhile password, or an account on a connected Jellyfin server; name, username, email, role (admin only offered to the owner) | People with a Plex account on the server sign in with Plex themselves once household sign-in is on. |
| D2Requests · nav | "Phone view" in the System group | Not in the nav | DESIGN-SYSTEM §6 (phase 1): the phone layout is the real phone view. |
| D2User · "See what Sam sees" | A link | Not built; "Review <title>" links to Requests when something is pending | Signing in as someone else is a security feature this phase doesn't need. |
| D2User · quotas | Stepper 0–10 per week | Adds a "no limit" step; a role select (owner only) and, for kids, "Show titles up to" (the country's certification ladder) | Seerr imports can carry "no limit"; the kids limit is phase scope. |
| D2User · notifications via Plex | "message in the app" | "Plex announces new titles itself": Plex has no API for messaging a person, so the path-scoped refresh right after the import lets Plex's own "new content" notification reach them; the outbox records the reason. A per-user ntfy topic is added for phone push | Phase scope asks for Jellyfin or Plex; this is what Plex allows. Web push is optional and not built; ntfy covers phone push. |
| D2Connections · library mapping | "✓ 86 series" per library, fixed root | A root-folder select per library (mapping editable); matched counts come from the server | Docker paths differ between servers and StayArrwhile; the owner may need to correct a match. |
| D2Connections · Emby | "Connect Emby" opens the add form | As drawn; testing answers "Emby isn't supported yet" | Phase scope: Emby is an interface stub. |
| D2Connections · add picker | Emby, NZBGet, Transmission, another qBittorrent, OpenSubtitles, FlareSolverr | Jellyfin, Plex and Emby; qBittorrent and SABnzbd open the client dialog; NZBGet and Transmission "arrive in a later phase"; OpenSubtitles "arrives in phase 7"; FlareSolverr "managed under Settings · Indexers" | Only what is built can be connected. |
| D2Connections · "Test all" | One button for all four | Each card tests itself (servers re-read their libraries when tested) | A server test also refreshes its library list; doing that for every server at once wasn't needed. |
| D2Notifications · channels | "Edit" / "Add SMTP server" / "Turn on" | "Set up" or "Edit" opens a dialog with the channel's fields (secrets shown as ••••last4), a use switch and "Send a test" | Every channel needs settings the mockup doesn't draw. |
| D2Notifications · held routes | Warn switch reading "held" | As drawn; routes to a channel that isn't ready are counted "held" in the footer | — |
| D2Notifications · digest | "Send test digest" | Also "What was sent" (the digest's text) after a test | A digest you can't read isn't checkable. |
| D2Phone · home | A separate household screen ("Hi Mia · new tonight", What's new, Your requests) | The Overview in viewer mode at phone width: the hero, a "Today" card with "Ask for something", the forecast and the rails (Recently imported, Your requests) | One Overview for both; members always get viewer mode. |
| D2Phone · Ask | Ask / Me too | As drawn on /ask, plus "Open" for titles already in the library; "✓ Asked" withdraws a pending ask | — |
| D2Overview · viewer mode | Toggle in the command bar | The toggle is the owner's and admins', remembered in the browser; members always see viewer mode. It hides the barometer, the gauges, the Wanted rail, "View queue" and the storm count, and adds the Requests rail and Play | Phase scope: role-based default, the toggle hides instruments. |
| D2Overview / Film / Series · Play | "Play S2E3 on Jellyfin" | "Play on Jellyfin" (or Plex, or both with "Ask each time") once the server has the title | The server is asked where the title is; nothing shows until it's there. |
| D2Setup · step 1 | Owner sign-in with Jellyfin or Plex | Still a local owner; the note says Plex links when Plex is connected in step 2 | No media server exists at step 1, so nothing can check a Jellyfin or Plex account yet. |
| D2Setup · steps 2–3 | Connected servers and clients | Real state: connect Jellyfin (key or admin sign-in), Plex (plex.tv PIN) or the Emby stub inline; the mapping table by section; household sign-in; clients tested before they're saved; the remote path mapping form | Phase scope: steps 2 and 3 fully work. |
| Sign-in page | No reference | "StayArrwhile / Jellyfin" choice and "Sign in with Plex" when a connected server allows household sign-in | Users sign in with local, Jellyfin or Plex accounts. |
| Your account | No reference | /account: your quotas, how you're told (the D2User notification grid) and linking Plex for your watchlist | Members change their own notifications and link Plex themselves. |
| ⌘K (members) | Add new | "Ask for it": Ask or Me too straight from the palette | Members request; they can't add titles. |
| D2General · "Require sign-in on the local network" | Off lets the LAN browse | The switch stays, with "isn't built yet, everyone signs in" | Anonymous browsing is left for the phase 9 review. |

## Phase 7

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Series · Subs column | Languages ("en", "en, cy") | Each language with its state: "● en", "○ cy", "▲ en"; the word (have, wanted, failed, searching) is in the tooltip and read out to screen readers | Checklist: the state per file (● have, ○ wanted, ▲ failed). These symbols follow the phase checklist (▲ = failed here), not DESIGN-SYSTEM's ▲ = wanted. |
| D2Series · facts | "Subtitles · en (+cy on S2E1) · synced" | The profile and counts across the files: "English + Welsh · ● 12 have · ○ 3 wanted · ▲ 1 failed" | Real data for every file. |
| D2Series · hero | Search missing, Manual search, Edit | Adds "Search subtitles" (when there are files and a profile) | Phase scope: a manual search from the item page. |
| D2Series · per-episode choice | — | Not built: "Search subtitles" covers the whole series; choosing a subtitle by hand is on the Film page | A button per badge in the dense episode table would break the 40 px target rule. |
| D2Film · Subtitles | Not drawn | A Subtitles section: each wanted language's state with a line of detail (provider, score, "synced, offset −0.42 s"; "inside the file"; "file on disk"), "Search subtitles now", "Choose a subtitle" (every candidate scored, with what matched, and Download) and "Try the sync again"; a "Subtitles" fact | Phase scope (manual search, scoring) and the checklist's state per file on the Film page. |
| D2Activity · pipeline | 04 Subtitles "Glass Harbour · fetching en" | As drawn ("Undertow · S02E03 · syncing en"); when idle "N kept unsynced · see Needs you" or "N fetched today". Phase 2's "04 Needs you" stage is gone; Needs you keeps its count in its heading | The reference's stage, now that subtitles exist. |
| D2Activity · Needs you | Import and request cards | Adds "▲ SUBTITLE KEPT UNSYNCED · ENGLISH" cards with "Try the sync again", "Find another subtitle" (blocks it and fetches the next best) and "Keep it unsynced" | Checklist: a failed sync keeps the unsynced file and is reported in Needs you. |
| D2Connections · OpenSubtitles | Add picker: username and password | A "Subtitle providers" card (account, ••••last4 key, downloads left today, reset time, fetched by StayArrwhile, Test / Edit / Remove); the form asks for the API key, username and password | OpenSubtitles.com's API needs an API key as well as the account; the quota is phase scope. |
| D2Import · Bazarr | "Map to subtitle profile" / "English only" | As drawn; after the import the profile exists ("English + Welsh", en then cy) and is the default when every film and series used it, otherwise it is set on each film and series that used it | Phase 7 consumes what phase 3 carried. |
| D2System | Health checks | Subtitle rows: "OpenSubtitles.com download quota used up" (▲ until 16:17, downloads resume at…), "sign-in refused", "ffprobe isn't available", "the subtitle sync tool isn't available", "N subtitles kept unsynced", and a "● ready" summary (downloads left, tool versions) | Checklist: quota exhaustion is a health warning with its reset time. |
| D2Settings · Media management | Not drawn | A "Subtitles" section: default subtitle profile, search on import, count subtitles inside the file, sync to the audio after download, offset check and its largest offset, look for better matches (days), and the ffprobe and alass versions found | The sync and its optional offset check need settings. |
| D2Profiles | Quality profiles and custom formats | Adds "Subtitle profiles": the list (◆ default), an editor (languages in order, forced, hearing-impaired, minimum score) and a subtitle profile per quality profile | Phase scope: a profile per quality profile; per item in the Edit dialogs. |
| Film and Series · Edit | — | A "Subtitles" select (as the quality profile says, no subtitles, or a profile), saved as soon as it changes | Phase scope: per item. |

## Phase 8

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Artist · album and track states | "✓ FLAC 16/44", "! MISSING", "… UNRELEASED", "→ WED 25 NOV" | "● FLAC 16/44", "▲ MISSING", "▲ MP3-320 · CUTOFF", "○ WED 25 NOV", "◐ 40%" (downloading), "✕ NEEDS YOU" (a doubtful import); track rows "● On disk", "▲ Upgrade wanted", "▲ Missing", "○ Unreleased", "◐ Downloading" | DESIGN-SYSTEM's status set (● ◐ ○ ▲ ✕); ✓, ! and → aren't in it. |
| D2Artist · album on disk | Primary "Play on Jellyfin" | "Search again", next to "Manual search" | The owner runs Plex and no Jellyfin, and handing an album to a media server needs that server's album ids, which phase 8 doesn't read. StayArrwhile doesn't play media. |
| D2Artist · selected album | Facts: released, files, format, size, path | Adds "edition" and an "Edition" select (StayArrwhile's choice, or yours, kept for imports); "Manual search" opens "Releases for …" with the shared release table | Phase scope: release selection per release group. |
| D2Artist · hero sun | The brass sun disc behind the title | Hidden below the phone breakpoint (640 px) | At 390 px it sat on the breadcrumb and the title. |
| D2Artist · readout | "albums 4 of 6 on disk", "metadata MusicBrainz", "next Wed 25 Nov" | As drawn, from the library; the hero sentence names the next release ("“Nightswimmer” is out Wednesday 25 November and will be grabbed automatically.") | Real data. |
| D2Artist · Also in music | Other artists' albums arriving or imported | Built from the Overview rails (albums of other artists downloading, out soon or just imported) | Real data. |
| Music (artist grid) | Not drawn | /music: square artist cards (an album cover, a status pill such as "▲ 3 OF 6 ALBUMS", "6 albums · 32 of 50 tracks"), a filter and "Add artist" | Needed to reach the Artist screen. |
| Add an artist | Not drawn | A dialog: "Search MusicBrainz", the results (type, country, since, genres; "● in library · open"), then quality profile, metadata profile, folder, which albums to monitor and "Search for missing albums once the track lists are in" | MusicBrainz takes one request a second, so it is asked only when you press Search. |
| ⌘K | Results and "Add" previews | Library artists in the results, and an action "Find the artist “…” on MusicBrainz" that opens Add an artist | Searching MusicBrainz on every keystroke would queue requests behind the 1-a-second limit. |
| D2Forecast · music lane | "→ WED 25 NOV · auto-grab" | Album cards "○ monitored" until the day before, then "◷ searched on release" (as episodes' "◷ auto-grab armed"), "▲ out · wanted", "◐ downloading", "● on disk"; "No albums out this week" when the lane is empty. The Artist hero says it in words: "“Nightswimmer” is out Wednesday 25 November and will be grabbed automatically." | Status set; the same rule as the series lane. |
| D2Activity · Needs you | Import and request cards | A doubtful album import shows its match: "✕ 44% confident · an import needs 80% · 0 of 8 tracks line up", a confidence bar, and each MusicBrainz track (number, title, length) against the file matched to it (its tags, length, file name) with the pairing's score and what didn't line up ("0:27 shorter, title differs"); "Import the matches anyway", "Block and search again", "Inspect files" | Checklist: a low-confidence match lands in Needs you with a side-by-side comparison. |
| D2Activity · queue and history | Film and episode titles | Album downloads read "The Northern Arc" with "album · Glass Weather (2022)" under it; history rows "The Northern Arc · Glass Weather" | Which album, not only which artist. |
| D2Profiles | Quality profiles and custom formats | A "Films & series / Music" switch. Music shows the music ladder (FLAC 24bit … MP3-96, Unknown), the five music custom formats (24-bit, 96 kHz and up, WEB, CD, Vinyl), a score preview with album release names, and "Metadata profiles" (◆ default "Albums + EPs", "Albums only", "Albums, EPs and live", "Everything") in place of subtitle profiles | Phase scope: music quality profiles, music custom formats, metadata profiles. Profiles of one kind never show the other's qualities. |
| D2Settings · General | MusicBrainz server | Adds "MusicBrainz contact (optional)" and the client's counter: "● Within the rate limit · N requests since start · 1 s between requests" and the User-Agent sent | MusicBrainz's etiquette asks for a contact; the counter shows the limit holds. With no contact the User-Agent carries the project page, never anything about the owner. |
| D2Settings · Media management | Film and series naming | Adds "Music": the pattern (default `{Artist}/{Album} ({Year})/{track:00} - {Title}`), its tokens and a live example | Phase scope: the naming template. Tags inside the files are never changed. |

**Metadata profiles** follow Lidarr: an album's primary type (album, EP, single, other) must be ticked, and an album with a secondary type (live, compilation, soundtrack, remix, …) also needs that type ticked. So "Albums + EPs" leaves out live albums and compilations even though they are albums. The Lidarr importer maps each artist's metadata profile by name ("Standard" → "Albums + EPs").

**MusicBrainz and the Cover Art Archive** were contacted once, in the owner-approved read-only check recorded in the phase 8 note (3 MusicBrainz requests, 1 to the Cover Art Archive and 2 redirect hops to archive.org for a JSON index; no image). Every test, the e2e suite and the Docker smoke use the fakes on 7727 and 7728 (`STAYARR_MUSICBRAINZ_URL`, `STAYARR_COVERART_URL`). The client keeps one request a second across the whole process (a mirror set in General settings: 10 a second), backs off on 503 and 429 (honouring Retry-After), and sends `StayArrwhile/<version> ( https://github.com/StayArrwhile/StayArrwhile )`, the public project page, unless the owner adds a contact (v0.4.3, item 114: the old address wasn't public). The nightly refresh runs at a minute of the night chosen once per install, and an artist MusicBrainz is too busy for is tried again an hour, then three hours, later.

## Phase 9 · review of all 21 screens

**How it was reviewed.** The hosted design canvas needs a sign-in the review browser didn't have, so `tools/design-viewer` renders the `.dc.html` sources locally (`node tools/design-viewer/serve.mjs`, then `/view/D2<Screen>`). Each reference was compared side by side with the build at 1440 px, using screenshots the e2e suite takes on the fixture library (`E2E_SCREENSHOTS=1`; Setup and Empty come from the keyboard-only run's fresh install), and D2Phone against the 390 px layout. All 21 were reviewed: Overview, Films, Film, Series, Artist, Search (⌘K), Forecast, Activity, Requests, User, Indexers, Profiles, Settings (media management), Connections, Notifications, General, System, Import, Setup, Empty and Phone. This section and the phase tables above are the complete list of known differences.

**Fixed during the review**

| Screen | What was wrong | Now |
|---|---|---|
| D2Film / D2Series · hero | The poster beside the title never showed, and Edit series stayed one column: the `tablet` breakpoint the classes used wasn't defined | `--breakpoint-tablet: 48rem` in the theme; the poster and the two-column dialog appear from 768 px |
| D2Films / D2Series · poster titles | Long single words ran past the card edge | Titles hyphenate inside the card |
| D2Indexers, D2Profiles, Media servers, Notifications | Item names in the body face | Names in the display face, as drawn |
| D2Overview · gauges | A long disk path pushed the gauge label onto several lines | The label is cut with an ellipsis; the full path is its tooltip |
| D2Empty · card 01, D2Import · summary, Settings | Text still said what "arrives in phase N", and `/settings/<section>` had a placeholder page | Present-tense wording ("FlareSolverr carried to Settings · Indexers", "brought in right after the import"); unknown settings sections go to General |
| D2Film / D2Series / D2Artist · hero | Tabbing to a control at the right edge scrolled the hero sideways | The hero clips its overflow |

**Earlier deviations resolved in phase 9**

| Entry | Resolution |
|---|---|
| Phase 2 · D2Films · filters | Quality and Genre selects as drawn (with Profile and the title filter); the sort is kept in the address |
| Phase 2 · D2Activity · queue "Pause all" | "Pause all (N)" / "Resume all (N)" across every connected client; per-item pause stays |
| Phase 4 · D2Overview (viewer mode, Requests rail, Play) | Built in phase 6 (see the Phase 6 table); phase 9 adds Needs you |
| Phase 4 · D2Forecast · advisories | The storm rules are complete: the disk running out before what's due, a lane with no indexer, and a film waiting on an estimated release date, alongside 4K-unlikely and pack-not-yet |
| Phase 5 · D2System (health checks only) | The whole screen: health checks with fix links, running jobs, CPU/memory/database/queue dials, backups, logs and about |
| Phase 6 · D2General · "Require sign-in on the local network" | Decided: everyone signs in. The switch is replaced by that statement and its reason (viewer mode, kids' limits and quotas need to know who is browsing) |

**Differences kept**

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2System · header and dials | "v0.1.0 · up 6 d 4 h · Docker linux/amd64"; CPU "peak 31% at 04:00"; memory "of 2 GB container limit"; database "vacuumed Sun" | The running version, uptime and platform; CPU with its core count and the last 24 hours' peak; memory against the container limit, or "no container limit set"; database size, SQLite version and WAL size; the queue's running, waiting and failed today | Real readings only. StayArrwhile doesn't vacuum on a schedule, so it doesn't claim one. |
| D2System · health checks | Nine fixed rows | A row per check that applies to this install (media servers, clients, root folders with the hardlink test, recycle bin, metadata, indexers, subtitles, backups, updates, and "Restored from a backup" after a restore), problems first, each problem with a link to the screen that fixes it; "Check now" | Checks follow what is set up; a row for something not configured would be noise. |
| D2System · backups | Download and Restore per row | Download, Restore (a confirmation saying a safety backup is taken first, then the restart) and Delete; "Upload a backup to restore"; kinds Scheduled, Manual, Before update, Safety and Uploaded; schedule and "keep N" in Settings · General | Phase scope: keep N, download, restore with confirmation and an automatic safety backup. Artwork is fetched again rather than backed up. |
| D2System · logs | Twelve rows | A virtualised list of the in-memory log (the newest 10,000 lines), level filter, search, and "Download logs" (the log files, with secrets already redacted) | A busy day writes thousands of lines. |
| D2Overview · Needs you | Not drawn | A row of what waits on a person: blocked imports, subtitles kept unsynced, storm warnings, System checks and requests to approve, each linking to where it's handled | Phase scope: the "Needs you" summary on Overview. |
| D2Forecast · storm cards | Fix and a secondary action | Adds "Snooze or dismiss": snooze a day, 3 days or a week, or dismiss until the problem clears or changes. A put-away card says until when, with "Show it again". Fixes that need a choice elsewhere (adding an indexer, more disk) link to that screen | Phase scope: dismiss and snooze. |
| D2Films · chips | All, On disk, Downloading, Wanted, Requested, Failed | All, On disk, Downloading, Wanted, Upcoming, Unmonitored | Requests are handled on Requests, which links each title; failed grabs and blocked imports surface in Activity's Needs you, where they can be fixed. (Replaces the phase 2 reason.) |
| D2Search (⌘K) | Scope buttons (Everything, Films, Series, Music, Commands); "9 results · 108 ms"; an Esc button | One list grouped In library / Add new / Actions, with a result count; type ">" for commands only; Esc closes. Library artists are searched, and "Find the artist … on MusicBrainz" opens Add an artist | Grouped results cover the scopes without another row of buttons; MusicBrainz is asked only on demand because of its one-a-second limit. (Replaces the phase 2 reason.) |
| D2Requests · awaiting approval | The card over a backdrop scene with the poster | The card on a plain panel, with the poster at its left | A request carries the title's poster but not a backdrop. |
| D2User · header | A hero with the sun, the avatar and a stats card on the right | The settings page header: breadcrumb, avatar, role line and name, then the four stats in a row | DESIGN-SYSTEM §4 keeps the hero backdrop for Overview, Series, Film and Artist; this is a settings page. |
| D2Settings · root folders | Full-width rows with a three-part bar (this folder, other folders, free) and "Add root folder" in the header | A card per folder with the same readings (dial, path, titles, size in this folder, "✓ writable · hardlinks OK", free on the volume) and its controls (default profile, Remove folder); adding one is a path field and a "Holds" select under the cards | Each folder's controls sit with it; adding needs a path and a kind. |
| D2General · Updates | Not drawn | An "Updates" panel: the check is off by default with no address; turning it on needs a releases address; it reads that address once a day and says on System when a newer version is out. StayArrwhile never downloads or installs anything | Phase scope: opt-in update check, never auto-update. |
| D2Phone | The household home at 390 px | As the Phase 6 entries: the Overview in viewer mode with the bottom tabs Home, Ask, Requests, Coming up; owners at 390 px see the instruments one per row | — |

## v0.1.3 · fixes from real-world testing (docs/field-notes.md)

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Films, D2Series · banner (F1) | No banner: the page opens on its title, counts and chips | A cinematic banner above the title: the latest imports (then the newest in the library) over their TMDB backdrops. Each slide has a "Just in" or "New in the library" mark, the title (a link), the year or episode, "Added 2 h ago · WEBDL-1080p", Play (Plex or Jellyfin, when there is a file) and Details. It moves on every 7 s, holds on hover and focus, and has a Pause button. Arrows, dots and the arrow keys move between slides. On a phone each slide fills the width and swipes (scroll snap). Under prefers-reduced-motion, or with Animate off, it doesn't move on its own and the Pause button goes. A scrim from the bottom and left keeps the words at 4.5:1 or better on any artwork | The owner asked for a streaming-style showcase of what arrived lately (field notes F1). It is built from HeroBackdrop's artwork rules: real art, and the dark fade is the only gradient. The carousel follows the WAI-ARIA carousel pattern: region "Latest films", each slide a labelled group, hidden slides inert. |
| D2Profiles · settings tab bar | No tab bar (Profiles was drawn as its own admin page) | Profiles is served at /settings/profiles under the settings tab bar, and /profiles (the sidebar's link) shows the same page and bar | The tab bar vanished on Profiles, so you couldn't tab on from there (field notes item 4). DESIGN-SYSTEM §6 lists Profiles among the settings sections. |
| D2Overview · Wanted rail | "Search all missing" | "Search all missing" (restored; the build had swapped it for "Open films"), plus Films · Series · Music links, each with its count and each opening that page already filtered. The subtitle counts each kind: "113 missing (78 films · 35 episodes) · 4 below cutoff" | The rail mixes films, series and music, and its one link opened only the whole film library (field notes item 5). |
| D2Films, D2Series, Music · filters | Chips not linkable | The state chip is part of the address (?state=wanted); Music gains a "Missing albums" chip (?missing=true) | So the Overview can open a page already filtered, and a filtered view survives a reload. |
| All · busy buttons | Not drawn | A busy button shows a small spinner (still under reduced motion). Some say what they do, "Adding…", and that is announced politely | A busy button looked exactly like an idle one; adding an artist seemed to do nothing for seconds (field notes item 6). |
| D2Artist · while albums arrive | Not drawn | A status line with a segmented bar: "Fetching albums from MusicBrainz… 2 of 4 pages (MusicBrainz allows one request a second)", then track lists album by album, then covers. Albums appear as each page arrives | Adding an artist now answers at once; the rest follows at MusicBrainz's pace (field notes item 6). |
| D2Connections · download client | Category and series category; card shows "films · tv" | Film, series and music categories, all three on the card. The card lists the folders the client saves to, each with a status (● Mapped, ● Seen, ◐ Mapping suggested, ✕ Mapping broken, ▲ Not visible) and, when StayArrwhile knows where a folder is mounted, "Add mapping …" in one click. "Remove after import" says it removes the files once seeding stops and needs seeding limits in qBittorrent | Field notes items 7, 10 and 14. |
| D2Connections · a failed save | "Some fields need attention" | A failed connection test is its own message ("The connection test failed. qBittorrent refused the username or password. … Nothing was saved."). One field at fault puts its message in the banner, and the first field in error is focused and scrolled into view | The field at fault was off screen and the banner didn't say what failed (field notes item 8). |
| D2Activity · importing, Needs you | "Importing"; Needs you choices are buttons | "Importing · 45% · 3.5 GB of 7.7 GB · 4 min left" with its own bar. A download waiting for qBittorrent to move its files says so. Needs you can offer a link ("Change the recycle bin") and a confirmed choice ("Replace without keeping the old file") | A copy to the NAS takes minutes and showed nothing; a recycle-bin failure only offered Try again (field notes items 11, 12). |
| D2Film · while importing | "Downloading" | "Importing · 45% · …" in the pill and the instrument, during the copy | The film page said "Downloading" for 10 minutes while the file was copied (field notes item 12). |
| D2Indexers · through Prowlarr | Not drawn | A row that reads through Prowlarr's feed says "◐ Through Prowlarr · Stops working if Prowlarr stops", with "Replace with a direct connection". That opens the add panel already filled in, except for the key, and removes the Prowlarr copy once the direct one is tested and saved. System · Health warns while any remain | Field notes item 9: the owner's indexers all stopped when Prowlarr stopped. |
| D2Settings · recycle bin | /media/.recycle | /media/_recycle by default; the field explains why there is no dot on a NAS share; a bin that can't be created is refused when saved, in plain words | The owner's NAS refused the dot-folder (field notes item 11). |

## v0.1.4 · fixes from real-world testing (docs/field-notes.md)

| Screen | Mockup | Build | Why |
|---|---|---|---|
| All tables · column headings | Plain mono headings | A sortable heading is a button inside the `<th>`: the word, then ▲ or ▼ in brass when sorted (a faint ↕ when not), `aria-sort` on the sorted column and "sorted ascending" for screen readers. A first click sorts the column's own way (biggest first for numbers and dates), the next reverses it. The sort is in the address (?sort=&dir=) and the Sort menu follows it. On Films, Activity's history, Requests, Users, Indexers and the Cardigann definitions | Field notes item 19. Films sorts on the server, because the table pages in. Series and Music have no table view, so Series keeps its Sort menu in the address and Music has no sort. |
| D2Films · wanted | Detail "<profile> · searching"; no search from the list | Wanted cards and rows have a Search button (busy while queuing, then "✓ Queued"). The Wanted view has "Search all wanted (N)" for exactly the films shown, filters included, with "progress in System · Running now, grabs in Activity". Detail says "searched 11 h ago · next search in 4 h". The Profile cell stays on one line, the full name on hover | Field notes item 17: "searching" showed when nothing ran, and the profile name wrapped over three lines. |
| D2Series · missing | No search from the list | The same Search on each missing series' card, and "Search all missing episodes (N series)" in the Missing view; the card line says "3 missing · searched 2 h ago" | Field notes item 17. |
| Music · Missing albums | Not drawn (the page shows artists) | "Missing albums" shows an album grid: cover with its state pill, title, artist (a link), year, "Wants 2025 · worldwide · Digital Media · 12 tracks", the state line, Search and Manual search (which opens the album with its manual search running). "Search all missing (N)" leaves downloading albums alone. The artist badge says "▲ 1 OF 7 ON DISK" | Field notes item 18: the chip kept the artists with any missing album, which changed nothing, and "1 OF 7 ALBUMS" read as "1 missing". |
| D2Artist · Edit | "Profile · Lossless" linked to Profiles | "Profile · Lossless" and a new Edit button open "Edit <artist>": Monitored, Quality profile, Metadata profile, New albums, Allow discography packs, and Remove from library (files stay on disk), like Edit on a film or series | Field notes item 16: none of these could be changed after adding. |
| D2Settings · root folders | Default profile on the films root | Every root folder has its Default profile; a music root lists the music profiles. Counts and sizes cover series and artists too ("3 series · 1.2 TB") | Field notes item 20. |
| D2Connections · library mapping | Not mapped / ✓ N titles | A library whose folder clearly belongs to another root says "▲ Check the mapping" with "Its folder M:\Media\Movies looks like /media/Movies, not /media/TV". An unmapped library says "○ Not mapped · Pick its root folder so imports there refresh it". Libraries are read again with each health check | Field notes item 21: a Music library added in Plex only appeared after Test, and Movies and TV Shows were found crossed. |

## F2 · Discover (docs/field-notes.md; no reference screen)

None of the 21 reference screens has a Discover page. The owner approved this design on 23 Nov 2026 ("Yes, as suggested"), with three choices: Discover replaces the Ask tab on the phone, the spotlight rotates like the F1 banner, and accounts approved at once see "Add" where everyone else sees "Ask". It is built from D2 parts: the Overview's poster rails, the F1 banner's backdrop, scrim and slide logic, D2Phone's Ask list and the Requests pills.

| Screen | Mockup | Build | Why |
|---|---|---|---|
| Discover (new, /discover) | Not drawn | Page title "Discover" with the quota as the eyebrow ("Sam · 3 films and 2 series left to ask for this week", or "no limit"). The Ask search at the top; while it has two or more letters, its results (the Ask list) replace the rows. Underline tabs All · Films · Series (in the address, ?kind=). Then the spotlight and the rows: Trending this week, "Because you have …" ×2 (the newest arrivals the viewer may see), Popular films, Popular series, In cinemas now, Coming soon, New on digital, On TV this week, "Browse by genre" chips and three genre rows (Family, Animation and Kids for kids' accounts). A row that comes back empty isn't shown | The owner asked for Seerr-style browsing without a title in mind (field notes F2). |
| Discover · spotlight | Not drawn | Up to six trending titles that aren't in the library yet, over their backdrops: "Trending #1 · Film", the title (it opens the detail), "2024 · ★ 7.4 · ○ NOT HERE", two lines of overview, Ask/Add and "More about it". It moves on every 7 s, holds on hover and focus, has Pause, and stays still under prefers-reduced-motion. On a phone the dots and buttons sit below the slide, so they never cover its buttons | The owner chose a rotating spotlight. The slide logic is the F1 banner's, now shared (features/library/carousel.ts and CarouselControls.tsx). Its dots and buttons are 44 px on a phone, the banner's too. |
| Discover · rows | The Overview's rails | Each row is a section with its title, a mono count ("20+" while more can load) and ‹ › buttons (desktop); the rail is a keyboard-focusable region. Posters are the PosterCard, with a new `compact` size (128×192 below 640 px, so a phone shows two and a half and swipes with scroll snap) and the router's link. Under each poster: "2026 · ★ 7.4" and one button | Rows load when they come within 600 px of the viewport (the first three at once), and fetch their next page as a rail is scrolled to its end. |
| Discover · poster states | PosterCard tags ("REQ · MIA", "▲ WANTED") | A corner tag, always a symbol and a word: "● IN LIBRARY", "◐ 62%" (with the segmented bar), "◐ ASKED", "◐ ON ITS WAY", "○ NOT HERE", "○ OUT 12 DEC". The button: Play (or Open) when it's in the library, Open while it's on its way, "✓ Asked" (cancels while pending) or "✓ Me too", "Me too" when someone else asked, and Ask (or Add) | DESIGN-SYSTEM §1. The states come from the server (requests.Describe), the same for Ask, ⌘K and Discover. |
| Discover · detail | Not drawn | A dialog (960 px); on a phone a full-screen sheet with the action in a bar along the bottom. The backdrop with the scrim, the poster, the title, "2025 · 52 min an episode · 15 · Drama, Mystery", the state as a pill, "★ 7.8 on TMDB", the overview, the cast (photo, name, part), a facts panel (network or studio, status, cinema and digital dates, first aired), and for a series its seasons with what the library has ("● on disk", "◐ 3 of 8 on disk", "◐ asked for", "○ not here"). Asking for a series: "All seasons, and new ones as they air", or pick seasons; for a series already in the library, ask for the seasons it doesn't follow. Once asked, the request's four steps and what happens next. Then "More like this". It lives in the address (?title=film-812010): Back closes it and a link to it can be shared | The owner's brief: backdrop, overview, cast, rating, runtime, seasons, the request action, and Play when it's in the library. |
| Discover · genre (new, /discover/genre/film/35) | Not drawn | A genre's titles in a grid, most popular first, more as you scroll; the same cards and detail | The genre chips needed somewhere to go. |
| D2Phone · bottom tabs | Home, Ask, Requests, Coming up | Home, **Discover**, Requests, Coming up. /ask (and "Ask for something" on the Overview and Requests) opens Discover with the search box focused | The owner's choice: Ask's search moved to the top of Discover. |
| Sidebar | Library: Films, Series, Music | Library: **Discover**, Films, Series, Music | Discover is for everyone, members and kids included. |
| Ask list · the verb | "Ask" | "Add" for accounts whose requests are approved at once (owners, admins, and anyone the owner set to auto-approve); "Ask" for everyone else. Both go through the same request flow | The owner's choice. |

## v0.2.0 · the Popcorn Galleon (F6, docs/brand)

The D2 design drew a gauge logo: a brass dial ring with a teal needle. The owner's brand replaces it with the Popcorn Galleon (docs/brand, commit cbd126e). The wordmark is unchanged, with "Arr" in house brass.

| Screen | Mockup | Build | Why |
|---|---|---|---|
| All · sidebar and headers (setup's import review, not found) | Gauge logo beside the wordmark | The galleon pared down to the app icon's ship (no foremast, lateen sail or rigging), at 34 px. It is `aria-hidden`, so the link's name stays "StayArrwhile overview" | The brand's rule: below 64 px use the app icon's geometry. |
| Sign-in, D2Setup · header | Gauge logo beside the wordmark | The full galleon (64 px) beside a 20 px wordmark | F6: the sign-in and first-run screens show the full logo. |
| D2System · About this install | Heading and facts | The full galleon (72 px) beside the heading, with "STAYARRWHILE v0.2.0 · the Popcorn Galleon" | F6: the About section shows the mark. |
| Favicon and PWA icons | Gauge on an ink tile | The galleon app icon: SVG favicon plus 32 and 16 px PNGs, Apple touch icon 180, PWA 192 and 512, and a maskable 512 (full bleed, with the ship inside the 80% safe zone). They are copies of docs/brand (`go run ./tools/icons`; a test fails if they drift). The service worker's cache is renamed (v2), so installed apps fetch the new icons | F6. |
| Tokens | Not in the D2 palette | `--brand-red`, `--brand-popcorn`, `--brand-popcorn-shade` and `--brand-sail-shade`, used only by the logo. The rest of the ship uses `--bg`, `--text`, `--brass-house` and `--teal` | Tokens, never hex (CONTRIBUTING.md); the hull stripes and popcorn are brand-only colours. |

## v0.2.1 · minimum seeders and default profiles (field notes items 23 and 24)

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Profiles · profile cards | "412 films · cutoff Bluray-2160p" | The same line ends "· 20+ seeders" when the profile has a minimum of its own, and the default profiles say "◆ default for films" (or series) in brass under it | The owner asked to see the minimum on each profile. |
| D2Profiles · editor | Name, upgrades, ladder, language | A **Minimum seeders** number field under "Upgrade until cutoff", with the rule in its help ("…the highest wins. Usenet is exempt, and a manual search can still override.") | Field notes item 24. |
| D2Profiles · Defaults (new) | Not drawn | A panel under the cards: **New films get** and **New series get**, saved as soon as they change | Discover, ⌘K and watchlists name no profile; before v0.2.1 they took the first profile by name. |
| Discover · detail | The request's steps | For the owner and admins, when the title is wanted and the last automatic search grabbed nothing: "▲ Nothing grabbed yet: needs 20+ seeders · the best had 3." and what happens next (members see only "on its way") | Status gets a symbol and words (CONTRIBUTING.md); the owner wanted to know why nothing arrived. |
| D2User · Pages (new, F7) | Not drawn | A Pages section above Permissions: a switch per page ("Show Films to Sam"), "◆ LANDS HERE" on the landing page, and Lands on, a choice of the allowed pages. For the owner and admins: "Owners and admins see every page and land on the Overview." | The owner's request: choose each person's pages and landing page. |
| Sidebar, phone tabs and ⌘K (members, F7) | Every library page | Only the pages the person may open. The phone tabs shrink to the allowed ones: a new member has Discover and Requests | Pages a member can't open aren't offered. |
| Overview at /overview (F7) | / | For someone whose landing page isn't the Overview, / goes to the landing page, and the Overview (if allowed) is at /overview | / is "home": where each person lands. |

## v0.2.2 · a more cinematic Overview (F3), off-site backups (F21) and item 22

None of F3 is in the D2 reference screens. The owner approved the design note (layout at 1440 and 390 px) on 25 Nov 2026 and chose to remove the Downloading rail and give the tint its own switch.

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Overview · hero (Docked) | One backdrop, or the rings art | While nothing downloads, the last 5–8 film and series arrivals' TMDB backdrops cross-fade every 10 s with a slow pan and zoom, under the F1 scrim. The headline ("Calm seas", or tonight's episode) and the dial or Today panel are unchanged. A glass caption under the headline: "● Docked · 2 h ago", "The Odyssey (2026) · 2160p", Play in Plex, and the F1 dots and Pause. Hover and focus hold it; under reduced motion one still image shows. A download in progress keeps the "Now arriving" hero | F3 part 1. Reuses the F1/F2 carousel (`useCarousel`, now with a fade mode). |
| D2Overview · Harbour board (new) | A Downloading poster rail | A table after Needs you: **Status · Title · Detail · Progress or time**. ▲ Delayed (stalled or blocked; the owner gets the reason and "Needs you ›" to Activity), ◐ At sea (downloading, %), ◑ Unloading (importing, the copy's progress), ● Docked (on disk; the time; the last 24 h, up to 6). The owner chose the sea words over the airport ones (Delayed stays). The status word and value sit on split-flap tiles (`--dial-face`, a hairline split) that flip only the characters that change, never under reduced motion; screen readers get the plain text. At 390 px the Detail column folds under the title. The Downloading rail is removed | F3 part 2; the owner chose the board over the rail. Status is a symbol and a word (CONTRIBUTING.md). |
| D2Overview · This week (new) | Not drawn | Four counters in a hairline grid (two by two on a phone): films, episodes, albums and GB imported in the last 7 days, on flip tiles, each with "▲ 4 more than last week" / "▼ 2 fewer" / "= same" | F3 part 3. Rolling 7 days, compared with the 7 before. |
| D2Overview · accent | `--brass` (or the chosen accent) | The latest arrival's poster colour, worked out once on the server and clamped so it reads at 4.5:1 on every dark surface and the button ink reads on it. Only `--brass` and `--brass-light` change, inside the Overview; status colours never do | F3 part 4. Settings · General · Interface · **Colour from the latest arrival** (on by default) switches it off. |
| Viewer mode and members (F3) | — | The hero, board and counters show in viewer mode and to members allowed the Overview (F7). Delayed rows say "Held up · being looked at", with no reason and no Activity link; "Your requests" replaces "Open activity" | The household view stays calm; reasons can name indexers. |
| D2System · Backups · Off-site copies (new, F21) | Not drawn | A panel under the backups table: **Off / Automatic** (scheduled backups and Back up now are copied), the folder (checked and created on save), copies to keep of each kind, the last copy's outcome (● copied … / ▲ the last copy failed …, with the reason), and the copies there, each with **Bring back to restore** (owner only) | F21. Health also warns when a copy fails. |
| D2Artist · while MusicBrainz is busy (item 22) | "0 of 0 released tracks" | "MusicBrainz is busy, trying again in 60 s." under the dial and as a status line over the albums | Item 22: a refresh waiting to retry counts as refreshing. |

## v0.2.4 · the phone pass

From the owner's phone screenshots (Chrome on Android, about 390 px wide) and an audit of every route at 360, 390 and 430 px, a phone held sideways (844 × 390), and 768 and 1024 px. The reference screens draw the phone only for the Overview (D2Phone); everything below is how the other screens fold on a phone.

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Forecast · below 640 px | The seven-column grid with a Lane column (D2Phone doesn't draw the Forecast) | An **agenda**: each day is a section ("TODAY 20 Nov · 3 arrivals · ▲ 1 warning"), its arrivals are full-width cards with the lane (Series, Films, Music) as a label beside the time, and a quiet day is one line ("Nothing due"). From 640 px the grid is unchanged | On a phone the grid showed two days at a time, the Lane column took a third of the screen, and card words wrapped one or two to a line. |
| D2Films, Series and Music · filters below 640 px | The filter row (status chips, title, profile, quality, genre, sort, view) | One **Filters** button (brass outline and a count when filters are on, e.g. "Filters 2"), with **Clear** beside it. It opens a sheet from the bottom (a Radix dialog: Escape closes it, focus returns to the button) with the same controls at full width and 44 px tall, **Clear all**, and "Show 42 films" to close. The filters stay set when the sheet closes; the list follows every change | The row took a whole phone screen before the first poster. |
| Phone tabs and sidebar · icons | A dial (Home), a compass (Discover), a bookmark (Requests), a calendar (Coming up) | **"Clean classic"**, the owner's pick: a house, sparkles, an inbox tray and a calendar with one day marked, in the same 2 px rounded line as the other icons. The current page's is brass. The sidebar shows the same four icons beside Overview, Discover, Requests and Forecast (the other sections keep the dot, in the same 18 px slot) | The owner disliked the old set; one icon per page everywhere. |
| Phone tabs · safe area | A 76 px bar | 76 px plus `env(safe-area-inset-bottom)` (and the side insets), with `viewport-fit=cover`; the page's bottom padding grows to match | The bar sat under the iPhone home bar and Android's gesture bar. |
| F1 banner, Discover spotlight, Overview caption · below 640 px | Dots, Pause, ‹ › over the bottom of the slide | "3 of 10", Pause, ‹ ›, in a bar **under** the slides (not over them). The dots are 40 × 40 from 640 px | Ten 44 px dots don't fit a phone: they wrapped onto the Play on Plex and Details buttons. |
| D2Film · History below 640 px | Date, event, release, detail on one line | Date, status chip and quality on one line, then the full release name on its own line, wrapping between characters only when it must | The release-name column was one character wide. |
| Discover · poster rows | A button under each poster | The button is exactly the poster's width (128 px on a phone) and its words may wrap; 12 px between cards | "Play on Plex" was wider than its poster and ran into the next card. |
| Discover · row titles | "Trending this week" | The loaded-titles count after a row's title ("20+") is gone | It read as an age rating. It counted posters loaded so far, which changed as you scrolled. |

## v0.2.6 · Play vs Add, phone tiles and section icons (field notes 53, 54 and 57)

| Screen | Mockup | Build | Why |
|---|---|---|---|
| D2Overview, D2Film, D2Series, F1 banner, Discover · Play | "▶ Play" as a brass primary button | **Cream** (`--play`, the `--text` cream) with dark text and ▶, a `play` button variant. Add and Ask stay brass; Asked and Me too stay outlined | On Discover, "Play on Plex" and "Add" were the same brass, so "watch it" and "get it" looked alike. Cream is never an accent, so it stays distinct under all four accents. |
| D2Films, D2Series, D2Forecast · stat tiles below 640 px | One row of tiles (the mockups draw the desktop only) | **2 × 2** (Films, Series); the Forecast's three are two plus one across the row. One row from 640 px, as drawn | Four tiles wrapped 3 + 1 with an empty grey cell at 360–430 px. |
| D2Film, D2Series, D2Activity, D2System · info strips | An even grid of facts | The cells of the last row grow to fill it, so rows can differ in cell width | An even grid left empty `--line` cells at the end of a short last row. |
| Sidebar (all screens) | Icons only on some entries; a dot on the rest, and on the current page | An icon for **every** entry, brass when current; the status moves to the right as a badge with a symbol and a word ("● 3", "▲ 1 down"), never a bare dot | The dots read as statuses, and Activity's brass dot looked like one. One icon per section everywhere. |
| Page headers, ⌘K "Go to" | No icons | The section's icon: 18 px brass before a page header's eyebrow, 18 px in ⌘K's results. Not on the Overview's cinematic hero, whose title is a film's | Each section has one icon everywhere, so it is recognised at a glance. |

## v0.3.0 · F25 phase 1: the shell, Home, Discover and the library as rows

The reference is `docs/design/f25/proposal/` (approved by the owner on 26 Nov 2026) and `docs/design/f25/plan.md`. Where the two disagree, the plan wins; the mock-ups' wording is a draft. The first table is where the plan was silent or two of its lines pulled apart: each was put to the F25 designer, whose rulings are recorded here (also in the build's shared notes as `v030-design-rulings.md`). The second is what the build changed on its own account.

### Where the plan was silent (designer's rulings, 26 Nov)

| Screen | Proposal or plan | Build | Why |
|---|---|---|---|
| Films · toolbar | "Filters as a sheet on desktop too" and "the v0.1.4 item 17 and 19 tests pass unchanged" (those use the Sort menu and the Title box straight on the page) | The view switch is Rows · Grid · Table (the buttons are still named "Poster grid" and "Dense table"). In Grid and Table, **Sort and the Title box stay in the toolbar**; Status, Profile, Quality and Genre fold into the Filters sheet, with the active ones as chips beside the button. In Rows the toolbar is the switch and Filters | A sort is not a filter, and the title box is the quick find. Both tests pass unchanged. |
| Films, Series, Music · remembered view | "the choice remembered" | Only the switch changes what is remembered. A `?state=`, `?sort=` or `?genre=` address, or a filter picked in Rows, shows the list (the grid, or the table if that was the list used last) without overwriting a remembered Rows. Back from "See all" returns to Rows at the same place. When a filter moves you from Rows to the grid, focus stays on Filters | So "See all" can land on a filtered grid without changing the page you open tomorrow. |
| Films · Collections row | A row of collection tiles | **Not in v0.3.0.** No placeholder row | Nothing stores a film's collection until v0.3.2's migration adds the column, with the collection banner. |
| Discover · Studios and networks | "Tidewater Pictures · 9 of 14 films here" | The library's top studios (films) and networks (series) as `TypeTile`s saying "9 films here" or "6 series here", with **no "of 14"**. A tile opens a grid of that studio's or network's titles from TMDB (`/discover/studio/<id>`, `/discover/network/<id>`), through the same kids' filter as a genre. Names in text, no logo images | The total would cost a TMDB call a tile. The TMDB id comes from a cached title's details and is then remembered for a month, so a warm cache makes no TMDB call. Unknown logos on unknown grounds can't promise their contrast. |
| Top bar · a member on a computer | The mock-up's bar is the owner's (Requests is on the bridge) | A member has no bridge, so their bar shows Requests when they have the page, in the phone tabs' order: Home, Discover, Films, Series, Music, Requests, Coming up. Admins get Requests only on the bridge | Otherwise a member couldn't reach Requests on a computer. |
| The owner's "View as the household" | The old command bar's "Viewer mode" | A switch labelled **View as the household**, where the toggle was: top right of the owner's Home, under the bar. On, it shows the household's Home from the same answer a member gets, with a line "This is Home as the household sees it" and **Back to your Home**. The owner's own Home is the Overview unchanged in the new shell | It is only on Home because that is the only page it changes. Home is re-ordered in v0.3.3, not now. |
| Discover · All / Films / Series | The desktop mock-up drops the tabs; the phone one keeps a segmented control | One `SegmentedControl` on both sizes, on the line between the spotlight and the first row. The spotlight follows it, and the choice stays in the address. The page's h1 "Discover" is visually hidden on a computer (the bar marks the page); the phone's top bar shows the title | One control, one place. |
| Indexers and Indexer settings | "One page called Indexers" (v0.3.3) | Until v0.3.3 folds them together they are two addresses. The bridge's "Indexers" is current for both, and both pages carry a nav of two links, "Indexers · Indexer settings", under the title (`aria-current="page"`, not tabs) | With the settings tab bar gone, the settings page needed a way in. `/settings/profiles` stays an address and shows Profiles. |
| The bridge · 640 to 899 px | A side list | The page takes the full width and "The bridge" in the bar opens the same list, with its groups and status words, in a `Sheet`. On a phone it is the More sheet | A scrolling strip would hide half the links and lose the groups and the "▲ 1 waiting" notes. |
| Preview card, peek sheet, spotlight · actions | A split Add (Add \| ▾), Details, Trailer ↗ | **One action plus Details.** The action is the one the title has today: Add, Ask, Me too, Play or Open. Play is cream, Add and Ask are brass, Details is quiet. "Asked" is a status (✓ and the word) once it can no longer be cancelled, not a dimmed button; while it can be cancelled it is still the button that cancels it. No placeholder for the split or Trailer | The split Add and the trailer key arrive with v0.3.2's Add dialog. |
| Music · rows | "Music uses square covers" | Just docked (albums, square covers), **At sea and wanted** (not "Missing albums"), then the top genres as rows of artists | One state has one row name on all three library pages. |
| Series · Next episodes | "wide stills" | One `StillCard` a series (its next episode), on the series' backdrop; the badge is when it airs, the caption names the series and the episode | Episode stills aren't stored. One card a series, so a backdrop never repeats in the row. |

### The designer's review of the finished screens (26 Nov)

Approved to tag after three fixes, all made. The review also accepted the six changes the build made on its own (the poster's spoken name, the hero's title and height, the shorter badge words, the "In the library" row, the preview card staying open, and the stronger scrims).

| Screen | As first built | After the review | Why |
|---|---|---|---|
| Films, Series · on a phone | The banner, then the Films · Series · Music switch 376 px down | **No banner below 640 px.** The switch, the sentence and the first row | The proposal's phone Library opens on the rows; the banner repeated the first poster's title and pushed it to the bottom of the screen. |
| Preview card, peek sheet · a title already in the library | Open and Details | **Open alone** when the action is Open. Play keeps Details beside it | Open and Details were two doors to two views of one title, which the plan's "one page per title" removes. |
| "Asked", once it can't be cancelled | ✓ Asked, in green | ◐ Asked, in the moving colour, as on the poster's badge; the badge is ○ Asked while it waits for a yes | A green tick reads as done, and ✓ is not one of the five status symbols. |
| Genre rows · a title that is simply here | ● Here on every card | No badge. Only what is wanted, moving or not out yet says so | The review's note: a healthy library should be quiet. |
| The title sheet · no media server | "Open" and "Open in library" side by side (from v0.2.6) | "Open in library" only beside Play | Both went to the same page. |

Left from the review's notes: an artist card in a genre row says "▲ Wanted" without a count (the row knows albums and albums on disk, not albums wanted; Music's pages are v0.3.3's), and a member's Requests tab shows a dot for requests still waiting on the owner (v0.3.3, with Requests). The review also asked to watch the preview card where it opens above a first-row poster and covers the spotlight's title.

### What the build changed

| Screen | Proposal or plan | Build | Why |
|---|---|---|---|
| Tokens · names | `--radius`, `--radius-pill`, `--radius-card`, `--radius-sheet`; `--gutter`; `--cream` | `--r-control`, `--r-chip`, `--r-card`, `--r-sheet` (`rounded-control`, `rounded-chip`, …); `--gut`; Play keeps v0.2.6's `--play` | D2 already uses `--radius` (4 px), `--radius-pill` (2 px) and `--gutter` (32 px). Version 2 is added beside D2, never swapped under it, so the new values have their own names. `--cream` was the proposal's stand-in for v0.2.6's token, as the plan says. |
| Type utilities · names | `type-hero`, `type-page`, `type-section`, `type-lead`, `type-label`, `type-readout` | `t-hero`, `t-page`, `t-section`, `t-lead`, `t-body`, `t-small`, `t-label`, `t-readout` | D2's `type-section` and `type-label` (capitals, mono) are still used by every screen that hasn't moved. Sharing the names would have changed those screens half-way. |
| `--scrim-left` | Strong to 34%, 0.55 at 52%, clear at 78% | Strong to **44%**, 0.55 at 60%, clear at 84%; a hero's words keep to the left 52% | The proposal's stops fit a 560 px column in a 1280 px frame. At 900 to 1280 px the same column reached the weak part of the scrim, and a sentence there fell under 4.5:1 on white artwork. A unit test and a browser test measure it. |
| Hero · below 900 px | The side scrim from the phone's width up | Below 900 px the words sit at the bottom on `--scrim-up`, and a hero's sentence (`t-lead`) shows from 900 px only. Chips, badges and buttons on artwork always carry `--scrim-strong`; only the title (large type) stands on a gradient bare | Between 640 and 899 px a side column is too narrow for a title. A sentence on the rising scrim could not promise 4.5:1. `--scrim-soft` ended up unused; a test keeps small text off it. |
| Hero · title size and height | 64, 52 or 40 px by the title's length; a fixed height | The same three sizes as a ceiling, and never larger than fits the title's longest word on one line of its column (set from the word's length and the column's width). The height is a least height: words that need more make the hero taller | At 1000 px wide "NORTHLIGHT" broke as "NORTHLIGH / T" and pushed the badge up under the top bar. Found by the contrast test, which now also checks both. |
| Top bar over a hero | `--scrim-top` (0.7 fading to clear) behind the bar | `--scrim-bar`: the strong scrim to 62% of a band 28 px taller than the bar, then clear | The bar's links sit half way down it, where `--scrim-top` had already faded too far for 4.5:1 on white artwork. |
| Poster card · what a screen reader hears | "Fathom, 2026, film, not out yet, Thursday 26 November" | "Fathom, Out 26 Nov, 2026 · ★ 7.1, film": the words on the card, in reading order, then its kind | WCAG 2.5.3 (label in name): a name that words the status differently from the badge fails it, and axe checks it on every poster. The title is first in the page and the artwork is drawn above it. |
| Preview card · where it opens | Beside the lifted poster, over its neighbours | **Under** the poster (above it when there is no room below) | The plan's own risk note: never over the pointer's path to the next card. |
| Preview card · keyboard | "Keyboard focus opens it straight away" | Also: Down moves into the card, Escape or Up comes back to the poster, and Tab from the card's last control returns to the poster. The poster says so (`aria-keyshortcuts`) | The card is drawn at the end of the page so it isn't clipped by the rail, which would have left its buttons out of reach by keyboard. |
| Carousel controls on a hero | "1 of 6", pause, ‹ › in the hero's corner | The same, with no dots, in the corner from 900 px and in a bar under the slides below that | v0.2.4's finding: over the slide they cover its buttons on a narrow screen. |
| Status chip | "◐ 4 at sea · ▲ 3 need you" for the bar; a tray of the same cards | Owners and admins only. "Need you" counts stuck downloads, requests waiting, indexers down and failed health checks. The tray is lines, each a link to where it is dealt with, with the clock and the next RSS run under them; "● Calm" when there is nothing | The harbour and Needs-you cards the tray will hold are v0.3.3's (`FlightCard`, `NeedsYouCard`). A member has nothing the chip counts, so they don't get one. |
| Status notes · Indexers | "▲ 1 resting" | "▲ 1 down" (spoken: "4 of 5 answering, 1 down") | The summary the shell reads knows how many aren't healthy, not whether each is resting or failing. Indexers says which in v0.3.3. |
| More sheet | Requests, Coming up, then Indexers, Connections, Profiles, "All settings", System | Requests, Coming up, then every bridge page but Activity (which is a tab), then Your account and Sign out | The plan's check asks for the bridge's pages; "All settings" would have been a second list. |
| Home · the household | "Your requests" as poster cards with a status badge; then Discover's rows | As drawn, with Discover's first three rows and "More on Discover". With nothing to show yet: a greeting and a way to Discover | `FlightCard` with `Steps` is v0.3.3's. |
| Home · the owner's Overview and the API | The Overview's household response feeds a member's Home | The household's Home has its own answer (`GET /home`), and `GET /overview` and `/overview/week` are now the owner's and admins' only | "Enforced on the server, not hidden in the page": the Overview's answer carried the pressure reading and the board for anyone with the page. A member's Home has no board (as the proposal says), so the old household board is gone with viewer mode. |
| Films, Series · grid cards | "Grid and Table stay as today's views" | The grids keep every filter, sort and bulk action but draw version 2 posters (badge in the corner, caption under, Search on a wanted poster top right). The table is unchanged | Nothing is half old and half new inside one screen. |
| Films, Series, Music · a library with nothing for any row | Rows with nothing in them aren't shown | One row, "In the library": the newest 20, with "See all" to the list | A handful of titles, none new, wanted or moving (a child's view of a small library), showed "No films yet" over a library that had some. |
| Preview card · pressing its button | Not said | The card stays open and shows the new state (Ask becomes Asked), and takes focus back if the pressed button was replaced | Closing on the press hid whether the request went through. |
| Films · "Search wanted" in Rows | A quiet button beside Filters | Not in Rows. "Search all wanted (N)" is where it was, on the wanted list ("See all" on At sea and wanted) | A one-click mass search with no count beside it is easy to press by mistake; the list shows what it will search. |
| Series, Music · genre rows | "See all" on each row | Films' genre rows have "See all" (the grid filtered by genre). Series' and Music's don't | Their grids have no genre filter yet. |
| Music · toolbar | Filters as a sheet | Rows · Grid, then in the grid "All artists · Missing albums" and the filter box, in the toolbar | Music has one filter box and one choice; a sheet for two controls is a click for nothing. |
| A title opened from the library | "From a row, a title opens over the page" | Discover's titles (and a member's Home cards that have no library page to open) open over the row with their own address. Library posters open the D2 film, series and artist pages, as before | The plan's interim: the routed sheet is Discover's detail until v0.3.2 makes one title page. |
| Search | "The palette opens from the bar's button and Ctrl K" | Also: `/ask` (the old Ask page) opens Discover with the palette ready, and the palette's "Go to" has The bridge | Discover's own search box is gone, and the palette already asked for titles for members. |

## v0.3.2 · F25 phase 2: the title pages, "Add with…" and Collections

The reference is `docs/design/f25/proposal/` (Film, Series, Add) and `docs/design/f25/plan.md` (its section headed "v0.3.1 · Title pages (F24) and Add with… (item 56)", released as v0.3.2 because the 58–61 patch took v0.3.1). Where the two disagree, the plan wins. The first table is where the plan was silent: each point was put to the F25 design reviewer before it was built, and the rulings are recorded here (also in the build's shared notes as `v032-design-rulings.md`). The second is what the build changed on the way. How the pages work now is in DESIGN-SYSTEM.md §10.

### Where the plan was silent (the design reviewer's rulings, 26 Nov)

| Screen | Proposal or plan | Build | Why |
|---|---|---|---|
| A title's address | "One route per title kind; a title not in the library resolves by TMDB id; redirects for both old forms" | `/title/film/<TMDB id>` and `/title/series/<TMDB id>` for every title, the library's included. Its tabs are sub-paths (`/title/film/812001/releases`). `/films/12`, `/series/7`, `/discover/title/film/812001` and `?title=film-812001` redirect to it. From a poster it opens over the page; opened directly it is a full page | One address that doesn't change when a title joins or leaves the library. Every library title has a TMDB id (the column is required and unique), so none needs an address by its library id. |
| Tabs | "Tabs: Overview, then for admins Releases · Subtitles · History"; a series has "Cast and details as a tab" | A film has no tab bar for the household. A series has Episodes · Cast and details for everyone. Owners and admins get Releases · Subtitles · History after a hairline, only for a title the library has. **Switching tabs replaces the history entry**, so Back leaves the title in one step | The reviewer's condition: Back from a title opened over a row returns to the row however many tabs were visited. |
| Your copy · who sees what | A `CopyPanel` with resolution, source, codec, HDR, audio, languages, size, group, file name, folder, "imported … from …" | The household sees the **watching facts only**: quality, resolution, source, codec, HDR, audio, languages, subtitles, size, length. The verdict against the profile, score, release group, file name, folder and where it came from are the owner's and admins', and **the server leaves them out of its answers** for everyone else (the title, film and episode APIs) | A path shows how the server is laid out, and friends get accounts later. Hidden in the page would still send it. |
| How StayArrwhile handles it | A quieter group under Details | Owners and admins only | Profiles, delays and searches are theirs to change. |
| TMDB can't be reached | Not said | A library title's page is drawn from what the library already has. Where the cast would be: "Cast and trailer aren't available right now." | Not an error panel over a page that mostly works, and not a skeleton that never ends. |
| Logo art | "Only use a logo over `--scrim-strong`; fall back to the text title when TMDB has no logo in the interface language" | The server keeps a logo only when it is a PNG in the interface language whose ink is light enough to read on the hero's scrim (it measures the image). A logo that passes stands where the text title would, with **no plate behind it**. The h1 still carries the title as text | A boxed logo reads as a sticker. The check is on the server so a dark logo never reaches the page. |
| Trailer | "Trailer ↗" on the hero | On the title's page only, as a link out to YouTube in a new tab. The preview card and the peek sheet have the split Add and Details | The app never loads or embeds anything from YouTube. |
| More, and a library title with no copy | "one primary action …, Trailer ↗, ⋯ More" | ⋯ More is the owner's and admins': Search releases, Automatic search, Search subtitles, Edit, Refresh from TMDB, and last, set apart, **Remove from library…** with its confirmation. A library title with no copy has no Play and no Add, so "Search releases" stands beside ⋯ as an outlined button, never brass. The household gets "Ask for more seasons…" on a series that has some | The app is already looking for it: Search releases is something they may do, not something they must. |
| Add with… · the fields | "profile, folder with free space, 'Add it for', search now"; "seasons as switches" | As drawn, plus **Future seasons** for a series and **Follow it** for a film. Follow it off turns "Start looking as soon as it's added" off and locks it, with "It will be listed but not looked for." A series has no "Follow it": its season switches and Future seasons say what is followed. With every season off and Future seasons on, only episodes that haven't aired are followed. Specials are left out, and the dialog says so | One sentence per switch; nothing that can contradict another. |
| Add with… · what one click uses | "the last choice is remembered per kind" | **One click always uses Profiles · Defaults.** The dialog opens on the last choice for that kind, says "Filled in from last time", and marks which profile is the default | A remembered choice must never change what the plain button does. |
| Add with… · the household | "Members keep one-click Ask; several allowed profiles gives them the profile field" | A member's arrow is there only when there is something behind it: a series' seasons, or more than one allowed profile. Folder, "Add it for", Follow it and Start looking are refused by the server when a member sends them | "Add it for" acts as someone else. |
| Collections row | "A row of collection tiles" (from v0.3.0), "2 of 3 here" | A collection is listed when the library has two or more of its films: "○ 2 of 3", "● All 2" (with "films in the library" under the name), the fullest first. A tile opens `/collection/<id>`: its films in release order. No "Add the missing ones" | That button is F12 (collections and franchise completion). The list goes through the kids' filter. |
| Season picker | "15 seasons get the Season menu" | Each season is a card on a rail with its count in words and a progress line, Specials last. The "Season…" menu appears from **seven** seasons | The reviewer: six cards fit a computer's width; past that a menu is quicker than the arrows. |
| Person page | "Photo, a few lines, their titles: in your library first, then the rest, each with Add/Ask" | A round photograph, what they're known for, a biography clamped to three lines with More, "In your library" as a row, then the rest as a grid of the usual posters (the action is on each poster's preview card, as everywhere) | The same poster everywhere; a long biography shouldn't push the titles off the screen. |

### What the build changed

| Screen | Proposal or plan | Build | Why |
|---|---|---|---|
| Preview card, peek sheet · a title already in the library | v0.3.0's review: "Open alone when the action is Open" | **No "Open".** Details is on every card, with Play beside it when a media server has the title | A title now has one page, the library's included, and Details opens it. "Open" would be a second button to the same place. |
| Your copy · the score | A small dial beside the verdict | The dial shows only when the profile has a score to upgrade to. Without one the score is one more fact in the list | A dial with no target has nothing to fill towards. |
| Your copy · before the file has been read | "from the release name" | Three sentences, by where the facts came from: "As Radarr read it. StayArrwhile reads the file itself in the background."; "From the release name. The file itself hasn't been read yet."; "The file couldn't be read (…), so these are from the release name." | Files brought over from Radarr and Sonarr already carry what those apps read, which is better than a parsed name and shouldn't be passed off as either. |
| Episode rows · subtitles | "quality chips, subtitles" on the row | The row's chips say what is inside the file ("Subs: EN, CY"). The per-language states (● have, ○ wanted, ▲ failed) and their actions are on the Subtitles tab, one group per episode file | A row has room for what the file is, not for a second table. v0.3.0's small `● en ○ cy` badges are gone with the old episode table. |
| Episode rows · anime | Not said | The absolute number rides with the date ("#19 · 8 Aug 2026") | Anime releases are named by it, and the old table showed it. |
| Series · the coverage dial and the season strip | "The coverage dial and the colour strip go" | Gone. A season's card says "3 of 8 · ▲ 2 wanted" with a progress line | As planned; listed because two D2 instruments leave the page. |
| Series you don't have, or without the Series page | "The same page" | The same hero and cast, with a plain list of seasons and what the library has of each in place of the picker and episode rows | The episode list is the library's; TMDB's season summary is all there is before that. |
| Film page · the nav | Not said | Films (or Series) is current in the bar for any title's page; the Back chip says Films, Series or Discover by where the title lives | A title that isn't in the library still belongs to "films" more than to nowhere. |
| Add with… · two people with one name | "Add it for" lists the household | Two accounts with the same name are told apart by their sign-in name: "Sam (sam.plex)" | A local account and a media-server account can share a name. |
| Switches · spoken name | Not said | A switch's name is its label alone ("Season 2"); on or off is its state | "Season 2, on, switch, on" said it twice. |
| Split button · the arrow | A narrow ▾ | 44 px wide on a phone, 40 px on a computer, whatever the button's size | The target sizes of the accessibility rules. |
| Hero · the title's size | v0.3.0: never larger than fits its longest word, at 0.84 em a letter | 0.92 em a letter | A title page has a poster beside the words, and in a sheet that column is under 300 px: "UNDERTOW", a word of wide capitals, broke as "UNDERTO / W". A browser test now opens titles in a sheet and as pages from 360 to 1440 px and fails on any word in two pieces. |
| More like this | A row under every title | The row isn't shown when it can't be loaded or has nothing in it | It is an extra on someone else's page. An error panel ("TMDB doesn't know that title") under a page that otherwise works read as the page failing. |
| "In your library", "2 of 3 in the library" | Not said | A title counts as in the library when the library follows it or has a file of it, on the person page, the collection page, the Collections row and a film's banner alike | A film that is only listed (added with "Follow it" off, no file) is badged "Not here" everywhere else; counting it contradicted its own badge. |
| Series · a season that isn't followed | "Nothing is missing from season 2" in place of a dimmed button | A season that isn't followed says "Season 15 isn't followed, so nothing is searched for.", and owners and admins get a quiet **Follow season 15** button beside the heading (when the series itself is followed) | Nothing is "missing" from it only because nothing is wanted; saying so read as "it's all here". |
| Your copy · the household, a file that came from Radarr or Sonarr | "As Radarr read it…" | No line. The owner and admins still see it | The household isn't told where a file came from, and "as the app it came from read it" said nothing. |
| File details (System) | "visible in System · Running jobs", "a Pause in System" | Its own "File details" panel on System: a state as a symbol and a word, files read of the total, Pause or Resume. Its pace follows System's Background work (Gentle or Normal) | One place for the count, the pause and the pace. It still shows in the jobs list while it runs. |

### The design reviewer's review of the finished screens (27 Nov)

Approved to tag after six fixes, all made (the reviewer read 27 of the 46 after pictures, the table above and the code behind the household's copy and "Add it for"). It accepted the build's own changes as listed above, with one word changed (the first row here).

| Screen | As first built | After the review | Why |
|---|---|---|---|
| Collections: the card, the collection's page, a film's banner | "2 of 3 here", "All 3 here" | "2 of 3 in the library", "all 3 in the library"; on the card the badge is "2 of 3" and the line under the name says "films in the library" | Everywhere else "here" means there is a file: "● Here" on an episode, "6 here" on a season, the "Not here" badge. Two wanted films aren't here. The count (followed, or with a file) is unchanged. |
| Your copy · below the cutoff | "Below the cutoff · Bluray-1080p · Still looking for Bluray-1080p." | When the copy already has the cutoff's quality: "Still looking for a better-scoring Bluray-1080p." The dial's readout says what it is out of: "Score 1800 of 2500" | The sentence named the quality the copy already has as the thing being looked for. |
| Dates on a copy | "Imported Wed 1 Jan, 20:00", for January 2025 read in November 2026 | A date in another year says which: "Wed 1 Jan 2025, 20:00" | Without the year it read as this January. |
| The bar on a title that isn't in the library | Films or Series marked; "Library" on a phone | The bar follows the Back chip: Films or Series when the library has the title (and the viewer may open that page), Discover when it doesn't | The chip said Discover and the bar said Films. |
| A library title that isn't followed | Brass "Add \| ▾" | "Follow \| ▾" ("Follow with…", the same dialog, its button "Follow" or "Follow season 2") | You can't add what is already listed. |
| A season that isn't followed | Directions: "Switch it on under More, then Edit." | A quiet "Follow season 15" button for owners and admins; everyone sees "Season 15 isn't followed, so nothing is searched for." | The step, not the way to it. |
| The Ask dialog's summary (a member) | "14 episodes will be added, and new seasons followed." | "You're asking for 14 episodes. The owner or an admin says yes or no." | Nothing is added until someone says yes, and a member has no Future seasons switch. |
| "No date yet" and "Ended" on the next-episode strip | ● | ○ | Neither is an ok state. |

Taken from its notes at the same time: a film's collection is the banner alone (the Details list repeated it), and the household's hero says "In your library" without "upgrade wanted" or "cutoff met", which are the owner's business.

Left for v0.3.3, from its notes: the collection and person pages badge a followed film "◐ On its way" where Films' own row says "▲ Wanted" (one in-flight shape for both, with Activity and Requests); an episode row's chips stack in three right-aligned lines at 1440 px where one would fit; the preview card over the spotlight's title is unchanged.

## v0.3.3 · F25 phase 3: Home, the harbour, Activity, Requests and the bridge

Built from `docs/design/f25/plan.md` (its section "v0.3.2 · Home, Activity, Requests and the admin pages", released as v0.3.3) and field notes item 62. The reviewer is the F25 design session. This completes version 2 (DESIGN-SYSTEM §11).

### Where the plan was silent (the design reviewer's rulings, 27 Nov)
The builder put eighteen points; the reviewer changed three (5, 8, 9), set conditions on four (2, 3, 10, 12) and agreed the rest.

| # | Point | Ruling |
|---|---|---|
| 1 | Order: Flight and Home, then Activity, Requests, Indexers and item 62, Profiles, each settings page, System, Coming up, the artist page, Setup/Import/Sign-in type; one commit per page | Agreed. |
| 2 | One `Flight` shape built by one Go function; words from one TS module | Agreed. A member's flight carries no client, indexer, score, release name or reason naming an indexer, and never anyone else's: left out on the server (`flightOf`, `householdReason`). |
| 3 | ○ Waiting, ◐ At sea (or paused), ◐ Unloading, ▲ Delayed with its reason, ● Docked, ✕ Lost | Agreed. ✕ Lost only when nothing will try again: a failed download is searched for again, so it is ○ Waiting, "The download failed; looking for another copy". |
| 4 | FlightCard compact, full and row; one story with all three | Agreed. |
| 5 | The owner's Home | **Changed:** the hero is the latest arrival with cream Play, else tonight's episode (a title at sea isn't something to watch; it heads the harbour board). The speed trace has its number beside it and is still; "View as the household" sits beside the Lede, off the artwork. |
| 6 | The tray: Needs you cards and flights, then See all, the clock and RSS | Agreed. |
| 7 | Activity: a sentence, Needs you, At sea, Waiting, Lately; Cards or Table, the table's sort in the address | Agreed. |
| 8 | Requests | **Changed:** no profile select or note on the card. The card says who asked and when, their allowance and the profile it would use, in words, then Approve \| ▾ and Decline. "Approve with…" (the Add dialog) gains the note; Decline asks for an optional reason in a small popover. |
| 9 | Indexers, one page | **Changed:** Add indexer is the page's one brass button and opens the picker in a sheet; it is not a group. A resting indexer doesn't count in "need you"; a failing one does. |
| 10 | Item 62's picker | Agreed, with conditions: the needs badge is a symbol and a short word, none for "no account"; FlareSolverr has three states (answering, not answering, not set up); "Save it switched off" when the test fails at the challenge or can't reach the site; `aria-activedescendant` in the list, Enter picks, Escape clears then closes; the Popular row follows the filters. |
| 11 | Profiles, one page with On this page | Agreed. |
| 12 | Settings pages as SettingsGroups with a stated save rule | Agreed, with conditions for any page that saves as you go: a text field saves on blur or Enter, says "● Saved" beside it, and a failure stays beside it with its fix. |
| 13 | System: health checks first; resources as readings | Agreed. |
| 14 | Coming up: storms above the week, days as columns of posters, lanes as a filter | Agreed. |
| 15 | The artist page on the title-page skeleton | Agreed. |
| 16 | Carry-overs from v0.3.2 | Agreed: "▲ Wanted" everywhere for a followed title with no file; an episode row's chips on one line at 1440 px; the artist card's count only if the server can say it truthfully; the member's Requests dot only when something is ready; the preview card over the spotlight left as it is, on purpose. |
| 17 | Failed states in words with a next step; Skeleton for loading | Agreed. |
| 18 | Dials only on pressure, disk, allowances, score against cutoff and the quiet-hours clock | Agreed. |

### What the build changed
- **Each settings page kept its own way of saving.** The plan's rule ("fields save as they change; a section with a Test has Save and Test") would have changed how General, Files and naming and Notifications save, and their tests. The pages keep today's mechanics (General and Files and naming: Save settings and Discard changes for the page; Notifications: Save settings, channels from their dialogs; Connections from their dialogs; Indexers group by group; Profiles: Save profile, with the defaults and formats as you change them) and each says so under its title. No page saves as you type, so ruling 12's conditions don't arise yet.
- **Profiles has no Delay section.** The plan lists one, but delay profiles have no editor anywhere today (they show only as "Held by delay profiles" on Activity). On this page lists what exists: quality profiles, defaults, qualities, custom formats, score preview, and subtitle or metadata profiles. An editor for delay profiles is a feature, not a re-layout.
- **The board is the Flight shape under its old name.** The Overview's `board` field keeps its name and its state codes (`inflight`, `taxiing`, `landed`, `delayed`), with `waiting` and `lost` added; `BoardRow` is gone. Each queue item now also carries its `state`, `reason`, title page and poster, so the live queue's cards (over Server-Sent Events) and the board's can't disagree; `testdata/flight/cases.json` is read by the Go and the web tests.
- **The owner's Home asks the household's Home answer for Just docked** (`GET /home`'s New in the library), rather than adding a second list to the Overview. The Overview no longer makes a "now arriving" hero; its hero is tonight's episode, used only when nothing has docked.
- **The hero is one picture, not a carousel.** v0.2.2's cross-fading Docked hero and the split-flap board are gone with their animation CSS: Home leads with the one latest arrival.
- **Settings · Indexers redirects to `/indexers#search-settings`;** the "Indexers | Indexer settings" pair of links is gone. The FlareSolverr panel's state is a pill beside "Search and FlareSolverr", and its numbers a sentence.
- **Media management is titled Files and naming,** as The bridge already called it, and **Users is titled People.** Field labels are unchanged.
- **Approve's button says "Approve"** (it said "Approve and search"); its accessible name is "Approve: <title>".
- **A held-up import keeps its own card (BlockedFix) on Home and Activity**, with its fixes, rather than a FlightCard; its heading is the flight's reason ("Sample only"), so the words still match the flight on the board, the tray, Requests and the title's page.
- **Coming up's tags use the five symbols:** "○ auto-grab armed" and "○ searched on release" (they were ◷), "● <fix>" for a fixed warning (it was ✓). Storm cards say "▲ Storm warning", "● Cleared", "○ Snoozed" in sentence case.
- **Requests' status words** use the five symbols too (▲ Pending, ○ Waiting, ◐ Approved, ◐ Looking for it, ● Docked, ✕ Declined, ✕ Failed); the requests table shows the request's flight pill.
- **Field labels, a switch's on/off word and every table's headings** moved to the reading face for everyone at once (they are D2 primitives every page shares); none of their texts changed.
- **The artist card's "▲ 3 wanted"** (carry-over c) is left: the artist list doesn't carry a wanted count today, and counting albums per card would add a query per artist on a 57-artist page.
- **Found on the way:** a release that was removed and blocklisted can never be grabbed again, even with Override ("already in the queue": the download's client id is unique). It is field notes item 69, for a later patch.
- **The palette's settings index is in the page, not on the server.** The plan listed "a settings search index for the palette" as server work; the groups and labels live in the web pages, so the index does too (`web/src/app/settingsIndex.ts`), and a test checks every anchor, heading and label in it against the page's own source, so it can't drift.
- **The page title scales on a narrow phone:** 34 px, down to 28 px below about 400 px wide (`clamp(28px, 8.4vw, 34px)`), so "NOTIFICATIONS" and its icon fit 360 px; a title still too long wraps rather than widen the page.
- **A link to a group waits for the page.** ⌘K, On this page and the old addresses (`/settings/indexers` → `#search-settings`) scroll to the group once the page's data has arrived; the router alone scrolled before the group existed.
- **A site in the picker is named by what it shows and needs** ("EXT needs FlareSolverr"); its type, language and line are its description, so the name stays short and axe's label-in-name holds.
- **The picker's Popular row** is EXT, 1337x, The Pirate Bay, YTS, EZTV, Nyaa and LimeTorrents. TorrentGalaxy is on the list but isn't among the bundled definitions, so it shows only if one is loaded.
- **Sites with a captcha at sign-in take a cookie.** 42 bundled sites ask for a captcha when signing in, which StayArrwhile can't answer; the picker's fix ("use your browser's cookie") needed somewhere to put it, so these sites get a Cookie field, used as the site's session. Editing such an indexer keeps the cookie; the edit dialog has no field for it yet.
- **"Needs FlareSolverr" also for the sites Prowlarr marks so.** The 55 bundled definitions whose notes say they need FlareSolverr (1337x and EZTV among them) are badged and have Route through FlareSolverr ticked when picked.
- **The edit dialog's site fields use the new TextBox and RadioList** too, since the picker and the edit dialog share them. Their labels are unchanged.
- **A failed test is a 422 problem with its `step`** (unreachable, signin, captcha, challenge); a save without the test is allowed only switched off, and the server enforces it. FlareSolverr's state comes from a 3-second ping of its address (never a solve), kept for 15 seconds.
- **A request's "what happens next"** says where its download is in the harbour's words ("Found. At sea, 62% done.", "Found and downloaded. Delayed: the import needs a look.") and no longer names the indexer, since the person who asked reads it too; the owner sees the indexer on the flight card.

### The design reviewer's review of the finished screens (27 Nov)
The reviewer looked at the after set at 3ac2789: Home, Activity, Requests (owner and member), the member's Home, Indexers, Profiles, General, System, Coming up, the artist and the album, the tray, Home at 390 px. It found its rulings built as given and accepted every change in "What the build changed". It asked for six fixes before the tag:

1. **One count.**
   - "At sea" in the chip counts what is at sea or unloading, never a delayed import.
   - Needs you is one list on the server: held-up imports, requests, storms, subtitle problems, and the failing checks with resting indexers left out (a check carries `resting`). Its total is the chip's number, the tray's cards and Home's "N waiting on you".
   - Cards past Home's three say where they are ("And 2 System checks need a look ›").
2. **One word for a resting indexer:** "▲ Resting until 14:20" in the table, System, a search's note and Coming up's advisory, with its real reason ("it asked to slow down"); "○ Switched off", not Disabled.
3. **The music artist and album pages on the title-page skeleton:**
   - square PosterCards with sentence-case badges;
   - captions in the reading font;
   - the album's facts as a DetailsList;
   - the owner's tools as tabs;
   - "▲ Wanted", and "followed" rather than "monitored" (on Coming up too).
4. **General:**
   - no "Open in viewer mode for members" (nothing has read it since v0.3.0; the stored field stays);
   - status lines (StatusText, for every page) in the reading font, sentence case.
5. **System's health statuses** are a symbol and a word ("● Reachable · 0 ms", "● 3 of 5 answering"), never a symbol and a number.
6. **The tray's held-up card is ▲**, as Home's and Activity's are.

Its notes, all taken:
- MB below 1 GB in the week's sentence;
- the arrival's colour kept to the hero;
- On their way shows six (held-up first) and See all;
- the definitions' sign-in in words;
- "1 challenge", "1 film";
- Lately's time and quality in the reading font;
- no status dot on the chosen profile;
- "Unknown title (TMDB …)".

**Second round (the fresh set at 15ebb6e, the after-only pictures and the music pages): approved to tag after one fix.** System counted a resting indexer as a check needing a look while the chip, the tray and Home did not. A health check now carries `resting`, the problem count leaves it out, and System says "1 check needs a look, 1 indexer is resting; 10 pass." (1d523a6). Its notes, all taken (ce38b72): "▲ Quota used until 11:00" for a used-up subtitle quota; "the search for wanted albums (titles)" for the job's old name; the tray's held-up line gives the flight's reason; and an album whose tracks share one status shows a dash per row, with "as the album" for screen readers. It also judged item 62 against its field-notes plan: done on every point.

**Signed off for the tag on 27 Nov.** In the reviewer's words, nothing drifts from the owner's decisions, and the four F25 decisions hold across the whole app: the top bar and The bridge, D2 calmed, one page per title, and Home for everyone with Coming up.

## v0.4.0 · The autopilot (F8, F13, F15) and the shell fixes (items 71, 73)

The new screens are built from the v0.3.x primitives; there are no new reference mockups for them.

### What the build added
- **Settings · Autopilot** (`/settings/autopilot`, on The bridge under Set up, after Connections, with a compass icon): three groups (Stuck downloads, Held-up imports, VPN guard; "stuck", as the harbour's words never say "stalled"), each with Off / Ask me (or Warn only) / Automatic as a SegmentedControl, its mode as a pill beside the heading, and its own Save. The VPN guard lists what each of its ways of telling saw, each with a symbol and a word; its address check is behind a switch ("Also check the public address", off) that shows its fields and says it is the only outside call.
- **The autopilot's cards** use NeedsYouCard: what is wrong as the title, the area ("Stuck downloads") as the subject, the next step, "What was tried" as a numbered list (Activity only), and the choices as buttons; ▲, as they wait on the owner. Home shows them among its three Needs you cards, compact.
- **Activity · Autopilot** is a new section after Waiting: every step the autopilot took or offered, newest first, with ● Rescued, ▲ Asked you, ○ Kept waiting, ◐ Tried again, ● Fixed itself, ▲ Paused, ● Resumed, ▲ Stopped trying, and ✕ for a step that failed. A download it is watching says so under its flight ("Autopilot · No seeders for 40 min: rescued … at 1 h"); a held-up import it is retrying is in Waiting with "◐ Fixing itself · try 2 of 3 at 14:05" and leaves Needs you until its last try.
- **History** says "Rescued" (▲, not ✕) for a download the autopilot removed, and "Grabbed again" for a release grabbed after an earlier download of it was removed (item 69).
- **The top bar's More** (item 73): when the bar's links don't fit beside Search, the chip, the bridge and the account, the last ones go into a More menu (a Radix dropdown, links inside), measured rather than set by breakpoints, so it works whatever an account's links are. More carries the brass underline when the page you're on is in it. The nav no longer scrolls sideways.
- **A phone's search field** (item 71): Discover, Home (the owner's and the household's) and the library start with a field-shaped button, "Search films, series and people", that opens the palette; from 640 px the bar's own Search box shows instead. DESIGN-SYSTEM's one search is kept: it is the same palette.

## F28 · The anchored sofa (built on main for v0.4.1)

The owner retired the Popcorn Galleon (v0.2.0) for a calmer brand, chosen over five rounds on 28 Nov 2026. It has three parts:
- a line-drawn sofa on a teal wave;
- the name in lowercase Fraunces, with "arr" in brass italic and the i of "while" drawn as a brass anchor;
- the tagline "Drop anchor. Stay a while."

The masters and their rules are in docs/brand. The reference screens still show D2's gauge logo and the Archivo wordmark.

| Screen | Mockup | Build | Why |
|---|---|---|---|
| All · the top bar (and import review, not found) | Gauge logo beside the Archivo wordmark | The sofa on its wave (`Logo`, 20 px tall) beside the outlined wordmark (`Wordmark`, 20 px type), from 1120 px (`bar:`). Below that the sofa alone. The link's name stays "StayArrwhile home" | F28. The wordmark is one image named "StayArrwhile", never spelled out letter by letter. |
| Sign-in | Gauge logo beside the wordmark, top left | The stacked lockup with the tagline, centred above the form. The sun is hidden below 900 px | F28: sign-in shows the main lockup. On a phone the sun sat behind the brass "arr" and anchor-i (it hid the galleon's "ARR" too). |
| D2Setup · header | Gauge logo beside the wordmark | The side-by-side lockup, as in the top bar | F28. The bar stays one line. |
| D2Setup · step 1 (welcome) | The wordmark as the title | The stacked lockup with the tagline. The heading is the name (`Wordmark`, 56 px type), read as "StayArrwhile". The welcome sun moves right (`-8%`) and is hidden below 1120 px | F28: the setup screens show the main lockup. The sun stays clear of the brass at every width. |
| D2System · About this install | Heading and facts | The sofa (48 px) beside the heading, and "stayarrwhile v0.4.x" with the outlined name | F28. "the Popcorn Galleon" is gone from the line. |
| Favicon and PWA icons | Gauge on an ink tile | The sofa on its wave on an ink tile (512, 192, the Apple touch icon at 180, maskable 512). Hand-cut 64, 32 and 16 px cuts. The SVG favicon is the 16 px silhouette, because a tab draws it at 16 px. The manifest lists only the PNGs, so an installed app uses the full drawing | F28. The owner chose the plain sofa over the one with a dropped anchor. |
| Tokens | Not in the D2 palette | `--brand-red`, `--brand-popcorn`, `--brand-popcorn-shade` and `--brand-sail-shade` are gone. `--font-brand` (Fraunces italic, self-hosted) is new, used only by the tagline. The mark uses `--text`, `--teal` and `--brass-house` | Four brand colours. Red stays a status colour only. |
| Music inbox (no reference screen) | None | Built from Found on disk's layout: a row per album with its state as a symbol and a word, its note, its guesses (each with **File as this**) or where its files would go, and **File it**, **Undo**, **Ignore** | A screen the reference set doesn't have; it reuses the primitives and the Found on disk page's shape. |
