# F25 · Build plan (v0.3.0, v0.3.1, v0.3.2)

> **Numbering (owner, 26 Nov, after this plan was written):** v0.3.0 shipped as written. v0.3.1 is now a back-end patch, so what this plan calls **v0.3.1 is released as v0.3.2** (title pages, F24 and item 56) and what it calls **v0.3.2 is released as v0.3.3** (Home, Activity, Requests and the admin pages). The headings below keep the numbers they were written with.

Written 26 Nov 2026. **The owner approved the proposal on 26 Nov 2026** (`proposal/index.html`): all four decisions as recommended. The build had not started when this was written. Parts that follow from a decision are marked **[D1]** to **[D4]**.

| Decision | Approved by the owner, 26 Nov |
|---|---|
| **D1** Shell | A top bar for everyone, and a side list only on the bridge (the admin side) |
| **D2** Identity | D2's palette, brass, galleon, sea words and limit dials stay; softer corners, calmer type, fewer dials |
| **D3** Title pages | One page per title, opened over the browse page from a row |
| **D4** Landing | Everyone lands on Home. The owner's is the Overview re-ordered; the household's is their own |

**Settled by the owner on 26 Nov:** the admin side is called **The bridge**; the bar says **Coming up**, not Forecast; **every user lands on Home** (D4). D1 to D3 were approved as recommended the same day.

## Rules for all three releases

- **One release per phase, each a gate.** Don't start v0.3.1 until v0.3.0's checks pass and the owner has used it.
- **v2 is added beside D2, never swapped under it.** New tokens and primitives live next to the old ones. A screen moves over whole, in one PR. Nothing is half old and half new inside one screen.
- **Before/after pictures are the first and last step of each release.** Before: run `tools\media.ps1 -Out <scratch>` on the fixture demo at the start, extended to the screens that release touches, at 1440 and 390 px. After: the same shots at the end. Both go in the release notes.
- **Tokens, not hex.** `docs/design/f25/proposal/tokens.css` is the proposed set. Copy the "New in v2" block into `web/src/styles/tokens.css` and the Tailwind `@theme`. v0.2.6 adds a cream token for Play: use its name, drop `--cream` here.
- **Every new primitive gets a story and a test**, and DESIGN-SYSTEM.md gets a version 2 written from `proposal/` (v0.3.0 writes §1–3 and §7, each later release adds its screens). Each release adds a DESIGN-DEVIATIONS section.
- **The guards stay on.** `web/e2e/v024-phone.spec.ts` and `layout.ts` cover every route; new routes are added to their list in the PR that adds the route. axe runs at 1440 and 390 px as in vf2-discover.
- **No new runtime dependencies** are expected. View Transitions are the browser's; TanStack Router already has `viewTransition`; Motion, Radix and cmdk are in.
- **Words.** The mock-ups' wording is a draft. The harbour words (Docked, At sea, Unloading, Delayed, Waiting) are used on every page; API codes don't change.
- **Commits** say the release and the item: "v0.3.0 · F25 shell: TopBar and StatusChip".

## v0.3.0 · Shell, motion, Discover and the library

**Goal:** the app has its new frame and the pages the household uses most. Every other page keeps working inside the new shell, unchanged.

### Screens
| Screen | What changes | Reference |
|---|---|---|
| Shell, desktop **[D1]** | `TopBar` (clear over a hero, glass after 20 px of scroll, solid on plain pages), nav by page access (F7), one search button, `StatusChip` with a tray, The bridge (owners and admins only), account menu. The bar says "Home" and "Coming up"; "Overview" and "Forecast" go from the navigation and the page titles. The sidebar goes. | Proposal · Shell, Home |
| The bridge **[D1]** | `BridgeNav`, titled "The bridge" with a ship's wheel icon; its tooltip is "Settings and upkeep" and the palette finds it under "settings", "manage" and "admin": Now (Activity, Requests), Set up (Indexers, Connections, Profiles, Files and naming, Notifications, People, General), Health (System). In v0.3.0 it only *wraps* today's pages; `SettingsNav`'s tabs are removed. | Proposal · Activity |
| Shell, phone | `TabBar`: owner gets Home, Discover, Library, Activity, More; members get Home, then Discover, Library, Requests and Coming up as allowed (five at most, so no More). `MoreSheet`. The top bar shrinks to a title, search and avatar. The drawer goes. | Proposal · Home, More |
| Home for the household **[D4]** | New, and built from this release's own pieces: `Hero` (the newest thing they can watch, or their latest arrival), Ready for you, Your requests (poster cards with a status badge now; `FlightCard` with `Steps` in v0.3.2), New in the library if they have a library page, then Discover's rows if they have Discover. It replaces the Overview's viewer mode; the owner's "view as the household" switch shows it. Everyone lands on it. The owner's Home in this release is today's Overview inside the new shell, renamed; it is re-ordered in v0.3.2. | Proposal · Home, Sam's phone |
| Library tab (phone) | `/library` with Films / Series / Music across the top; it remembers the last one. | Proposal · Library |
| Discover | Shorter spotlight on `Hero`; rows on `Row`/`Rail`; `PosterCard` v2 (corner badge, caption under, no button); `PreviewCard` on rest and focus; `PeekSheet` on tap; `TypeTile` row for studios and networks; the page's own search box goes. | Proposal · Discover |
| Films, Series, Music | Rows view as the default (Just docked, At sea and wanted, Next episodes for series, Recently upgraded, Collections for films, the top genres), a summary sentence in place of stat tiles, Filters as a sheet on desktop too. Grid and Table stay as today's views behind the switch, with the choice remembered. | Proposal · Films |
| Title detail, interim **[D3]** | Discover's dialog becomes a routed sheet with its own address (`/discover/title/film/123` renders as a page when opened directly). Its content is unchanged until v0.3.1. | — |
| Search | The palette opens from the bar's button and Ctrl K as now; on a phone it opens full-screen from the magnifier. | — |

### New primitives
`TopBar`, `StatusChip` (+ tray), `BridgeNav`, `TabBar`, `MoreSheet`, `Sheet`, `Hero` (replaces `HeroBackdrop` + `GlassPanel` on moved screens: scrim tokens, pan, title scaled by length, optional logo art), `Row`, `Rail` (arrow keys move within, Tab moves between rows), `PosterCard` v2, `StillCard`, `TypeTile`, `PreviewCard`, `PeekSheet`, `Skeleton` (card, row, hero, text), `Lede`, `SegmentedControl`.

Also: the type utilities (`type-hero`, `type-page`, `type-section`, `type-lead`, `type-label`, `type-readout`), the motion tokens, and a `useViewTransition` helper that skips the transition when motion is off.

### Server work
- Small. A `rows` endpoint for each library kind (or filters on the existing list endpoints) for "recently added", "recently upgraded", "in flight or wanted" and "by genre", each capped at 20, so a rows page costs a handful of queries, not one per poster.
- The summary sentence's counts (the stat tiles' numbers already exist).
- Discover: studios and networks for a row. TMDB's `production_companies` and `networks` come with title details; cache them as the other Discover lists are cached. No new TMDB calls on a warm cache.
- **Landing on Home [D4].** F7 stores each member's pages and landing page, and `overview` is one of the pages. A new migration adds `overview` to every member's and kids account's pages and sets their landing page to it, once. New accounts get the same by default. The owner can still pick another landing page for one person in People. The page keeps its code (`overview`) and its addresses (`/` and `/overview`); only the label becomes "Home". `forecast` likewise keeps its code and address and is labelled "Coming up".
- The household's Home reads what exists: the Overview's household response (arrivals in plain words), the person's own requests, the library's "recently added" rows above, and Discover's cached lists. Kids' limits apply through the same filter Discover uses. Nothing an admin sees (Needs you, the full board, instruments, other people's requests) is in the member's response: enforced on the server, not hidden in the page.
- `openapi.yaml` first, then `make gen`.

### Risks
| Risk | Why | What to do |
|---|---|---|
| Everyone's landing page changes at upgrade | The owner asked for it, but a member who opened on Discover now opens on Home | Say so in the release notes; one migration, run once, never again on later upgrades, so a landing page the owner sets afterwards sticks. A member with no pages at all keeps opening on their account page, as today. |
| The shell touches every e2e spec | Selectors for the sidebar, the drawer and the tabs are everywhere in `web/e2e` | Do the shell first, alone, in one PR. Keep accessible names where the thing is the same ("Films", "Open menu" → "More"). Update `helpers.ts` once; don't patch spec by spec. |
| Old addresses | Bookmarks, notification links, the PWA's start URL | `/indexers`, `/profiles`, `/settings/*`, `/system`, `/activity`, `/requests`, `?title=` all keep resolving. Add a redirect test listing every old path. |
| The rows page is slower than the grid | Several queries and more images above the fold | Cap rows at 20; lazy-load rows below the fold (Discover already does); check the 10k-film fixture stays under the current time-to-first-poster. |
| View Transitions differ between browsers | Firefox 144+ has them without transition *types* | Don't use types. One named element (the poster) and the root cross-fade only. A browser without the API gets a cut. Test the fallback by stubbing `startViewTransition` away. |
| Hover previews get in the way | Sweeping along a row sets cards off | The 350 ms rest; close on leave at once; never over the pointer's path to the next card; no preview on touch. |
| Keyboard order in rails | A roving tab index is easy to get wrong | One `Rail` primitive, tested: arrows, Home/End, Tab leaves the rail, focus returns to the poster after a sheet closes. |
| Text on real artwork | The fixture's art is flat colour, real backdrops aren't | New test: each scrim token composited over white must give `--text` and `--text-2` 4.5:1 (numbers are in `tokens.css`). Add two bright fixture backdrops to the e2e fakes. |
| Service worker | Installed PWAs cache the old shell | Rename the cache, as v0.2.0 did for the icons. |
| v0.2.6 overlap | It adds sidebar icons, cream Play and 2 × 2 stat tiles | Reuse its icon set in `TopBar`, `BridgeNav`, `TabBar` and the palette. Its stat-tile fix is superseded on the three library pages only. |

### Checks (pass/fail)
- [x] Before shots taken at 1440 and 390 px: Overview, Discover, Films, Series, Music, a film, a series, Activity, Indexers, Settings · General.
  - Taken on v0.2.6 with `tools\media.ps1 -Shots` (`web/e2e/v030-shots.spec.ts`), 44 pictures, plus Coming up, Requests, the drawer and a member's landing page.
- [x] Desktop: no sidebar; the top bar shows only pages the signed-in person may open; `aria-current` on the current one; The bridge only for owners and admins; no nav item or page title says "Overview", "Forecast" or "Manage".
  - `v030-shell.spec.ts`: the owner's and a member's bars, the bridge door, and every nav name and page title checked against the three words.
- [x] Phone, owner: five tabs, More opens a sheet listing Requests, Coming up and the bridge's pages. Phone, new member: Home, Discover and Requests.
  - `v030-shell.spec.ts` ("phone, owner" and "phone, a new member"); a member has no More.
- [x] After the upgrade, an existing member who landed on Discover opens on Home and still has every page they had; a new member opens on Home; a landing page set in People afterwards survives a restart and a second upgrade.
  - Migration 00015; `TestHomeLandingMigration` (a v0.2.6 database upgraded, then re-opened and migrated again) and `pages_test.go` for new accounts.
- [x] A member's Home shows Ready for you and their own requests, and nothing from Needs you, the board, the instruments or anyone else's requests (checked against the API response, as Sam and as Theo). Theo's Home shows no title above his limit.
  - `TestHouseholdHome` reads `GET /home` as Sam and as Theo; `/overview` and `/overview/week` now answer 403 to a member. In the browser: `v030-browse.spec.ts` (the kids account) and `v022.spec.ts`.
- [x] Every old address in the redirect list lands on the right page.
  - `v030-shell.spec.ts` ("every old address still lands on the right page"): 35 addresses, with `?title=`, `/ask` and the old settings ones.
- [x] Discover at 1440 px shows a full row of posters without scrolling; no poster has a button under it; the corner badge is a symbol and a word.
  - `v030-browse.spec.ts`, first test.
- [x] Resting on a poster for 350 ms opens the preview; focus opens it at once; Escape closes it; a phone tap opens the peek sheet.
  - `v030-browse.spec.ts` (the preview card; the peek sheet) and `v2.test.tsx`. Found on the way: Radix heard focus and Escape first and closed the card or lost focus; both fixed.
- [x] Films opens in Rows; Grid and Table still have every filter, sort and bulk action they have today (the v0.1.4 item 17 and 19 tests pass unchanged).
  - `v030-browse.spec.ts` ("Films opens in Rows"); the two v0.1.4 tests are untouched and pass. Sort and the Title box stay in the toolbar (designer's ruling).
- [x] From a row, a title opens over the page; Back returns to the same scroll position and the same poster has focus. The address reloads as a full page.
  - `v030-browse.spec.ts` ("a title opens over the row with its own address").
- [x] Poster → sheet animates in Chrome; with reduced motion, with Animate off, and with the API stubbed away it cuts, and nothing else changes.
  - `v030-browse.spec.ts` counts the view transitions in each of the four cases; `viewTransition` has unit tests.
- [x] The scrim contrast test passes; axe is clean at 1440 and 390 px on Discover, Films and the shell.
  - Unit: every scrim token over white. Browser: pixels sampled under the hero's words, its chips and the top bar on pure white artwork at 1440, 1000 and 390 px. `--scrim-left` and the bar's scrim were strengthened to pass (DESIGN-DEVIATIONS).
- [x] `v024-phone.spec.ts` passes for every route at 360 and 390 px, as owner and as a member.
  - With the new routes added. It caught the tabs 4 px apart, the title page's action bar under the tab bar and 20 px season tick boxes; all fixed.
- [x] Time to first poster on the 10k fixture is no worse than v0.2.6 (record both numbers in the release notes).
  - 120 ms against 125 ms (warm median of ten, 10,416 films, same machine); both are in the release notes.
- [x] After shots; DESIGN-SYSTEM.md version 2 (§1–3, §7, the shell and browse screens); DESIGN-DEVIATIONS (v0.3.0); field notes updated.
  - The after set is beside the before set; the README screens were re-taken; the designer's rulings and every change from the proposal are in DESIGN-DEVIATIONS.

## v0.3.1 · Title pages (F24) and Add with… (item 56)

**Goal:** one page per title that reads well and says what you have, and one add flow.

### Do this first: the file facts
**Found in the audit.** `media_files.mediainfo_json` is `{}` for films and episodes StayArrwhile imported itself (`internal/importer/importer.go:474`, `series.go:385`). Files migrated from Radarr carry Radarr's `mediaInfo` shape (`internal/migrate/run.go`); files the subtitle service probed carry its own shape (`internal/subtitles/service.go`). The "your copy" panel needs one shape for all of them.

1. **One stored shape** (`library.FileFacts`): container, duration, video (width, height, codec, bit depth, HDR kinds including Dolby Vision, frame rate), audio tracks (codec, channels, Atmos or DTS:X, language, default), subtitle tracks (language, forced, format), `probedAt`, `size`. Keep the subtitle service's fields inside it so it has one reader.
2. **A video probe at import.** `internal/audio/ffprobe.go` already runs ffprobe for music; lift the runner into a shared package and add the video parse. Probe after the file is in place, off the import's critical path: a failed or missing ffprobe never blocks an import.
3. **A backfill job** ("Read file details"), scheduled, low priority, a few files a minute, resumable, visible in System · Running jobs. It reads the owner's library and writes only to the database.
4. **Readers for the old shapes**: convert Radarr's `mediaInfo` on read, so migrated films show facts before the backfill reaches them.
5. **No ffprobe?** The panel shows what the release name parsed to (resolution, source, codec, group), labelled "from the release name", and Health says ffprobe is missing, as it does for subtitles.
6. **Tests:** recorded ffprobe JSON in `testdata/ffprobe/` for SDR 1080p H.264, 2160p HEVC HDR10, Dolby Vision profiles 5 and 8, TrueHD Atmos, multi-audio, and a broken file. Never the owner's files; the fake ffprobe from phase 8 serves them.

### Screens
| Screen | What changes | Reference |
|---|---|---|
| Film page **[D3]** | `Hero` with a Back chip, the title scaled or as logo art, tagline, `MetaChips`, one primary action (cream Play, or brass Add/Ask), Trailer ↗, ⋯ More. Tabs: Overview, then for admins Releases · Subtitles · History. Overview: synopsis, `CopyPanel` (or where the title stands when there's no copy), `CastRow`, `DetailsList` in two groups, More like this. | Proposal · Film |
| Series page | The same hero; `NextEpisode`; `SeasonPicker`; `EpisodeRow` list with expandable facts; Cast and details as a tab; admin tabs as on films. The coverage dial and the colour strip go. | Proposal · Series |
| Titles you don't have | The same page: Discover's dialog content (cast, seasons, the request's steps, more like this) moves in, and the dialog is retired. | Proposal · Film, note 7 |
| Person page (small) | Photo, a few lines, their titles: in your library first, then the rest, each with Add/Ask. `/person/:id`. | research.md §6 |
| Collection banner | "Part of The Northern Coast · 2 of 3 here" on a film, linking to a simple list of the collection. The full collection page waits for F12. | research.md §6 |
| Add with… **[item 56]** | `SplitButton` (Add \| ▾) everywhere Add appears; `AddDialog` with "What to get" (seasons as switches, locked when here) and "How to get it" (profile, folder with free space, "Add it for", search now), single-choice fields hidden, last choices remembered per kind. A sheet on a phone. The palette's add form is replaced by it. Members keep one-click Ask; several allowed profiles gives them the profile field. | Proposal · Add |
| Odd states (F24 item 8) | "Nothing is missing from season 2" in place of a dimmed Search missing; "Imported from Sonarr on 21 Nov" in History. | Proposal · Series, notes 5–6 |

### New primitives
`MetaChips`, `TitleLockup` (length scaling, logo art, accessible name), `CopyPanel`, `CastRow`, `PersonCard`, `DetailsList`, `SeasonPicker`, `EpisodeRow`, `NextEpisode`, `SplitButton`, `AddDialog`, `Steps`, `CollectionBanner`.

### Server work
- The file facts, above. A `copy` object on the film and episode APIs.
- TMDB: **crew** (the client keeps cast only today: `tmdb.Credits`), release dates by type (cinema, digital, disc), studio or network, original language, collection, logo images, videos (trailer key only), person details and credits. All cached like Discover's (credits 7 days). All through the existing rate-limited client.
- Trailers are a link out to YouTube. Never an embed, never a request to YouTube from the app.
- Request API: optional `profileId`, `rootFolderId`, `monitor`, `seasons`, `searchNow`, `onBehalfOf` (admins only, checked on the server), with today's defaults when absent. "Remember last choice" is stored per user and kind.
- A migration for any new columns (logo path, collection id); never edit an old one.

### Risks
| Risk | Why | What to do |
|---|---|---|
| Probing a big library is slow or noisy on the disk | Thousands of files over a network share | Throttle; skip files unchanged since the last probe (size and mtime); pause while imports run; show progress and a Pause in System. |
| ffprobe output varies | Dolby Vision and HDR are in side data, Atmos in a profile string | The recorded corpus above, table-driven tests, and "unknown" rather than a guess. |
| Two pages become one | Deep links to `?title=` and to `/films/:id` both exist | One route per title kind; a title not in the library resolves by TMDB id; redirects for both old forms; tests for each. |
| The page is long | More sections than today | Fixed order, admin tools behind tabs, each tab its own address, rows below the fold lazy-loaded. |
| "Add it for" misused | It acts as another user | Admins only, enforced on the server, recorded in History ("H added this for Sam"). |
| Logo art fails contrast | White or dark logos on any backdrop | Only use a logo over `--scrim-strong`; fall back to the text title when TMDB has no logo in the interface language. |
| Kids' accounts | Cast, people and "more like this" could surface titles above their limit | Reuse `requests.Describe`'s filtering for person and collection lists; test with Theo's account. |

### Checks (pass/fail)
- [x] Before shots: a film with a copy, a film without, a series mid-season, a long-running series (12+ seasons), each at 1440 and 390 px.
  - 27 pictures of v0.3.1 at 1440, 1000 (the heroes) and 390 px, plus a title that isn't in the library and Films, in the build's notes (`v032-shots\before`). The long-running series is the fake TMDB's The Long Watch (15 seasons and specials).
- [x] A newly imported film shows resolution, source, codec, HDR, audio, languages, size, group, file name, folder and "imported … from …" within a minute, on the fakes.
  - `TestImportedFilmGetsItsFacts` (the read is queued off the import's path), and in the browser `phase2.spec.ts` and `v032-titles.spec.ts` (Northlight's panel: 2160p, Blu-ray remux, HEVC, Dolby Vision, TrueHD 7.1 Atmos, its size, group, file, folder and "from" the indexer).
- [x] The backfill fills the fixture library and survives a restart half-way; with ffprobe missing the panel says "from the release name" and Health says why.
  - `TestFileFactsBackfillGentle`, `TestFileFactsSurvivesRestart`, `TestFileFactsPauseAndResume`, `TestFileFactsWaitsForImports`, `TestFileFactsWithoutFFprobe`, `TestImportWithoutFFprobe`. Recorded ffprobe output only (`testdata/ffprobe/`).
- [x] Film page: exactly one primary button; Play is cream; the hero's text passes 4.5:1 on the two bright fixture backdrops; a 40-character title doesn't overflow at 390 px.
  - `v032-titles.spec.ts` counts the filled buttons, measures every word of the hero on Kestrel's and Fathom's backdrops at 1440, 1000 and 390 px, and fits the 40-character title at 390 and 360 px.
- [x] Series page opens on the newest season with episodes; Specials is last; the picker works with arrows and by keyboard; 15 seasons get the Season menu.
  - `v032-titles.spec.ts` on The Long Watch, and `titleWords.test.ts` (`openingSeason`, `seasonOrder`). The menu shows from seven seasons (the reviewer's ruling; DESIGN-DEVIATIONS v0.3.2).
- [x] An episode row expands to synopsis and file facts; the list doesn't scroll sideways at 360 px.
  - `v032-titles.spec.ts` (Undertow, an episode that is here) and the phone guards at 360 and 390 px.
- [x] Director first in cast and crew; a face opens the person page; kids' accounts see only allowed titles there.
  - `TestTitlePage` (the fake TMDB lists the writer first), `TestTitlePageAccess`, and `v032-titles.spec.ts` with a kids account of its own (the fixture's Theo has no password to sign in with).
- [x] Add: one click adds with the defaults (the v0.2.1 tests pass unchanged). ▾ opens the dialog; the choices are sent and used; the last choice is remembered per kind; single-choice fields are hidden.
  - `TestAddWith`, `v021.spec.ts` unchanged, and `v032-titles.spec.ts` (the profile and "Start looking" chosen, used, remembered and offered next time; one click still uses Profiles · Defaults).
- [x] A member with one allowed profile sees Ask only; with two, sees the profile field. "Add it for" is refused for non-admins by the API.
  - `v032-titles.spec.ts` (403 for `onBehalfOf`, `searchNow` and `monitored` from a member) and `TestAddWith`.
- [x] The same dialog opens from Discover, a title page, the palette and Approve ▾.
  - `v032-titles.spec.ts` opens it from all four.
- [x] "Nothing is missing…" and "Imported from Sonarr…" show where they should.
  - `v032-titles.spec.ts` on the fixture Sonarr's Undertow.
- [x] Phone guards, axe and the redirect list pass. After shots; DESIGN-SYSTEM.md version 2 (title pages); DESIGN-DEVIATIONS (v0.3.1); F24 and item 56 marked done in field notes.
  - the guards open the new pages at 360 and 390 px as the owner and a member; `v030-shell.spec.ts` lists the old addresses; the after set is in the notes (`v032-shots\after`); DESIGN-SYSTEM §10; DESIGN-DEVIATIONS (v0.3.2); field notes "Released in v0.3.2".

## v0.3.2 · Home, Activity, Requests and the admin pages

**Goal:** finish the re-work, so the automation features (v0.4.0 on) are built in the new look.

### Screens
| Screen | What changes | Reference |
|---|---|---|
| Home **[D4]** | The Overview re-ordered: `Hero` (latest arrival, or tonight's episode), Needs you with actions in place, the harbour board as `FlightCard`s, Just docked, Tonight and this week, then the `InstrumentStrip` (pressure and disk keep their dials; speed gets a trace; indexers a sentence). The weather headline becomes the strip's title. This week's counters fold into the lede. The household's Home (built in v0.3.0) gets `FlightCard`s with `Steps` for Your requests, so a request looks the same there as on the Requests page. | Proposal · Home |
| Status tray | The chip in the bar opens the same Needs you and harbour cards from any page. | Proposal · Home, note 5 |
| Activity | Lede, Needs you, At sea, Waiting, Lately. `FlightCard` with sizes, client, indexer, score and the release name underneath. The header gauges and the pipeline band go; sort and filter stay on Lately and on a "Table" view of the queue. | Proposal · Activity |
| Requests | Lede; Waiting for you as `RequestCard` with Approve \| ▾ and Decline; On their way as `FlightCard`s; allowances as small dials; Arrived as a row. Members: Your requests with `Steps`. The Users table moves to People. | Proposal · Requests |
| Indexers | Lede, one table with the fix on the row, then `SettingsGroup`s. Settings · Indexers folds in; download clients live only in Connections. | Proposal · Indexers |
| Profiles | One page on the bridge with a section list (Quality profiles, Defaults, Custom formats, Delay, Metadata); one editor pattern. `ScoreBand` unchanged. | — |
| Settings pages | Connections, Files and naming, Notifications, People (and a person), General: each as `SettingsGroup`s with a heading, a sentence of help in the reading font, fields beside it, and one visible save rule (fields save as they change; a section with a Test has Save and Test). An "on this page" list for the long ones. | Proposal · Indexers, note 3 |
| System | Health checks first with their fixes, then jobs, backups, logs, about. The resource dials become one `InstrumentStrip`. | — |
| Coming up (Forecast) | Desktop takes the phone agenda's lesson: days as columns of poster cards, empty days collapsed, storm warnings above the week. Lanes become a filter. | audit.md · Forecast |
| Artist and album | Moved to the title-page skeleton: hero, discography as a row of covers, tracks as rows, admin tabs. | audit.md · Artist |
| Setup, Import, Sign-in | New type scale and buttons only. Structure untouched. | — |

### New primitives
`FlightCard` (compact, full and row sizes), `NeedsYouCard`, `RequestCard`, `InstrumentStrip`, `SettingsGroup`, `OnThisPage`, `HealthRow`. Retired after this release: `HeroBackdrop`, `GlassPanel`, the stat-tile strip, `Sidebar`, `SettingsNav`, `CommandBar`.

### Server work
- One "in flight" shape for a title wherever it appears (the harbour board's `board` rows are close): state, progress, speed, ETA, client, indexer, score, release name, who it's for, and the reason when waiting or delayed. Activity, Requests, Home, the tray and the title pages all read it, so the words can't drift.
- Needs you actions as API calls usable from any page (most exist on Activity today).
- A settings search index for the palette (page, group and field names).

### Risks
| Risk | Why | What to do |
|---|---|---|
| The widest release | Ten or more pages | Order: `FlightCard` and Home → Activity → Requests → Indexers → the settings pages one PR each → System, Forecast, Artist. The app is usable after each PR. |
| Losing power-user density on Activity | Cards show fewer rows than a table | Keep a Table view of the queue with today's columns and sort; cards are the default. |
| Settings regressions | Many forms, some save per field and some per page | Move one page per PR; keep every field's label text, so e2e selectors and the owner's memory both survive; `useFocusFirstInvalid` stays. |
| Merging the two Indexers and two Profiles pages | Old addresses, the item 4 history | Redirects; one test per old address. |
| Home hides something the owner relied on | The Overview's gauges are familiar | Everything that leaves Home is one click away (strip → Activity, System); before/after shots called out in the release notes; the pressure dial stays. |
| F7 landing pages | `/` is each person's landing page; `/overview` exists | Keep both; "Home" is the label for the page at `/` or `/overview`. The stored landing pages were moved to Home in v0.3.0; nothing changes again here. |

### Checks (pass/fail)
- [x] Before shots of every page this release touches, at 1440 and 390 px.
  - v0.3.2's Home (with a pending request and a stuck import), Activity, Requests as the owner and as a member, the member's Home, Indexers and Indexer settings, Profiles, each settings page, a person, System, Coming up, an artist and an album, at 1440 and 390 px and the heroes at 1000 px, in the build's notes (`v033-shots\before`), taken by `v033-shots.spec.ts` on the release before.
- [x] Home: with a pending request and a blocked import in the fixture, Needs you is directly under the hero and Approve works there without leaving the page.
  - `v033-flights.spec.ts` (Needs you is the section after the hero; Pella's request for Tinplate Coble is approved from Home and the page stays) and `v022.spec.ts` (the order at 1440 and 390 px).
- [x] The same download looks and reads the same on Home, the tray, Activity, Requests and its title page (one component; a story shows all three sizes).
  - `v033-flights.spec.ts` compares Tinplate Coble's state, pill and line on all five; `flight_test.go` and `flight.test.ts` read the same `testdata/flight/cases.json`; `FlightCard.test.tsx`; the story "Version 2/Harbour".
- [x] Harbour words are used on every page (a test greps the UI strings for "downloading", "importing", "stalled" as status words).
  - `v033-flights.spec.ts` reads Home, Activity (cards and table), Requests and the title page; `harbour_test.go` checks every reason the server gives; `TestFoundWordsUseTheHarbour` a request's next step.
- [x] Activity: Needs you is first; each card says what happened and has a primary fix; the Table view keeps sort in the address.
  - `v033-flights.spec.ts` (the held-up import's card and its fix; Cards or Table with `?view=table&qsort=…&qdir=…` kept on reload), `phase7.spec.ts` and `phase8.spec.ts` (their Needs you cards).
- [x] Requests: one-click Approve; Approve ▾ opens the Add dialog; members see steps and Play when ready.
  - `phase6.spec.ts` and `phase9.spec.ts` (Approve in one click; "Approve with…" with the note), `v032-titles.spec.ts` (the same Add dialog), `v033-flights.spec.ts` (the member's steps), `TestApprovingSaltmarshNotifiesSam` (the member's ready count).
- [x] Indexers opens with a sentence naming what is resting and until when; exactly one page is called Indexers and one Profiles; old addresses redirect.
  - `indexersLede.test.ts`, `phase5.spec.ts` (the lede with Breakwater's rate limit, and `/settings/indexers` landing on `#search-settings`), `v030-shell.spec.ts` (every old address, `/settings/profiles` among them), `v026.spec.ts` (the bridge's resting and failing words).
- [x] Every settings page uses `SettingsGroup`; no help text is in the code font; no label is in capitals; each page states how it saves.
  - `v033-shots.spec.ts`' after set; the phone guards and axe on every page; `[data-save-rule]` under each title; `settingsIndex.test.ts` checks the groups and labels the palette finds against each page. Each page kept its own way of saving (DESIGN-DEVIATIONS v0.3.3).
- [x] System shows health checks first.
  - `phase9.spec.ts` ("Health checks" is the first section; Resources are readings, no meters).
- [x] Dials remain only on: library pressure, disk, allowances, score against cutoff, and Notifications' quiet-hours clock.
  - Activity's gauges, System's resource meters, the artist's coverage dial and the stat tiles are gone (`v026.spec.ts`, `phase9.spec.ts`, `v013.spec.ts`); Home's instruments keep pressure and disk.
- [x] No status is colour alone anywhere (the Forecast legend and episode strip are gone).
  - `phase4.spec.ts` and `phase9.spec.ts` (storm words with their symbols; no legend), `v026.spec.ts` (statuses are words), the five symbols in Coming up's tags and Requests' words.
- [x] Phone guards, axe on every route, the redirect list. After shots; DESIGN-SYSTEM.md version 2 complete, with D2's §4 and §6 marked superseded; DESIGN-DEVIATIONS (v0.3.2); F25 marked done in field notes.
  - `v024-phone.spec.ts` at 360 and 390 px, `phase9.spec.ts` (axe on every route), `v030-shell.spec.ts`; the after set in the notes (`v033-shots\after`); DESIGN-SYSTEM §11 (§4 and §6 marked superseded); DESIGN-DEVIATIONS (v0.3.3, this section's release); field notes "Released in v0.3.3" (F25 complete, item 62).

## Not in v0.3.x

Raised by the research or the audit, and worth a field-notes item each if the owner wants them:
- **Rows the owner can edit** on Discover and the library (order, on/off, custom rows), as Seerr's customisable sliders.
- **A full collection page** and "complete this collection" (F12, v0.6.1).
- **"Leaving soon"** rows (needs F9's clean-up rules, v0.5.0).
- **A light theme.** The tokens would allow it; nothing asks for it.
- **TMDB logo art for music** (there is none; artists keep text titles).

## If a decision is ever reopened

1. **[D1]** If the owner later prefers the icon rail (option B) or keeps the sidebar (C): v0.3.0's shell work shrinks, `BridgeNav` becomes the rail, the phone plan is unchanged, and `Hero` loses its full bleed on desktop.
2. **[D3]** If the two detail views stay separate: v0.3.1 restyles Discover's dialog and the library pages separately, and the person page links to the dialog.

Answered on 26 Nov and already in the plan above: **[D4]** everyone lands on Home (the household's Home and the landing migration are in v0.3.0); the admin side is "The bridge"; the bar says "Coming up".
