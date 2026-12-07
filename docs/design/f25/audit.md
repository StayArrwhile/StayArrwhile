# F25 · Audit of today's app (v0.2.5)

Written 26 Nov 2026. It covers every screen, with what's wrong, what's missing and where the flow breaks.

**What it's based on:**
- the fixture-demo screenshots in `docs/brand/readme/screens` (Overview, Discover, Forecast, a film page, three phone screens) and the v0.2.4 before/after phone shots in the shared notes;
- the page source in `web/src/features` at 56ea7f8, read screen by screen;
- the owner's own reports: F24, F25 and items 53 to 57 in `docs/field-notes.md`.

**What it isn't:** no new screenshots were taken. `tools\media.ps1` runs the whole Playwright suite, and the v0.2.6 session is using CI. Screens without a screenshot (Series list, Music, Activity, Requests, the admin pages) were audited from source, and are marked *(from source)*. The v0.3.x build sessions take the before shots as their first step (see `plan.md`).

**Owner's points** are tagged **[F24]**, **[53]** … **[57]** where they come from the field notes.

## The five problems behind most of the findings

1. **Everything is the same size and the same colour.** There are three type sizes in practice: a huge display title, 13–14 px body, and 11–13 px mono in the same off-white. Mono is used for facts, labels, help text, breadcrumbs and values alike, so nothing has priority. **[F24]**
2. **Text sits on artwork with only a bottom fade.** `HeroBackdrop` has one gradient, top to bottom into `--bg`. The left side, where the breadcrumb, meta line and synopsis sit, has no scrim. On the fixture's flat colour blocks it reads; on real TMDB backdrops it doesn't. **[F24]**
3. **Facts are dealt out as equal boxes.** The hairline grid treats "Delay profile" and "Size" and "Path" as the same kind of thing, wraps them at whatever width it has, and leaves an empty grey cell where the last row runs short. **[F24] [54]**
4. **The app is organised by subsystem, not by what a person came to do.** The sidebar lists twelve places in three groups. The household needs three of them. The owner's two daily questions ("what's new to watch?" and "does anything need me?") are answered on different pages with different visual languages.
5. **The same title looks different everywhere.** A film in flight is a table row on the harbour board, a different row in Activity, a card in Requests, a poster tag in Films, a gauge on its own page. There is no one object to recognise. **[F25]**

## Shell and navigation

**Sidebar (desktop, 232 px)**
- Twelve entries in three groups (Library, Automation, System) shown to the owner all the time. Discover sits under "Library" although it is the opposite of the library; Overview, the landing page, is fifth.
- Only four entries had icons; the rest showed a dot that read as a status. **[57]** (v0.2.6 is drawing the icons.)
- Counts are bare numbers in brass or grey ("4", "1", "3/5", "2") with no word. "System 2" means two health warnings; "Forecast 4" means four arrivals; they look the same.
- The sidebar takes 232 px from every artwork-led page, so heroes are never full-bleed.
- The disk meter described in DESIGN-SYSTEM §3 isn't visible in the current sidebar screenshots.

**Command bar**
- The search box looks like a text field but is a button that opens the palette. Discover has a second, real search field directly beneath it, so the page shows two search boxes with different behaviour.
- The readout ("FRI 20 NOV 11:00 · RSS 11:14 · ↓ 0.0 MB/s") is unlabelled mono. The household sees the clock half of it for no reason.
- On artwork pages the bar is an "overlay" variant; on admin pages a "solid" one. It scrolls away with the page, so on a long page search and the account menu are gone.

**Phone**
- Four tabs: Home, Discover, Requests, Coming up. **Films, Series, Music and Activity have no tab**; the owner reaches them through the hamburger at the top-left, the hardest corner to reach. The owner uses the phone daily.
- Viewer mode's switch wraps under the command bar onto its own row on the Overview (visible in `phone.webp`).
- The top bar repeats on every page and spends about 60 px on a search button and an avatar.

**Flow**
- **Back is unpredictable.** A title opened from Discover is a dialog with a `?title=` parameter; the same title opened from Films is a page. Closing the dialog and pressing Back do different things depending on how you arrived.
- **Two detail views for one title.** Discover's dialog (cast, seasons, more like this, ask) and the library page (file, search, history) each hold half of what you'd want to know. A film you own shows cast in one place and its file in the other.
- **⌘K is the only way to add with a profile** **[56]**, and it's invisible on a phone, where there's no keyboard shortcut and the search button's label is truncated ("Search, add or run a…").
- **Deep links mostly work** (filters and sort are in the address, item 19), but the Discover dialog's address doesn't open as a page on its own.

## Overview (owner's landing page)

*Screenshot: `overview.webp`.*

**What's wrong**
- Six bands compete: weather headline, pressure barometer, four gauges, Needs you, This week, the harbour board. The one that matters most to the owner, **Needs you, is third**, in small warn-tinted boxes with less weight than the idle gauges above it.
- The headline ("CALM SEAS") takes the biggest type on the page to say nothing is happening.
- "Library pressure … 999 mb" is charming and opaque. The line under it ("1429 of 1463 monitored titles on disk. 34 wanted · 408 cutoff unmet · 0 failed") is the real content, in the smallest type.
- The four gauges show idle needles most of the day (0 B/s, 0 active). A dial is the right picture for a quantity with a range and a danger zone (disk), and the wrong one for a count.
- The harbour board's flip tiles for "DOCKED" and the time are low-contrast and hard to read at a glance; the status column is the widest and says the least.
- "This week" tiles are four equal boxes of one digit each.

**What's missing**
- Anything to *watch*. The just-docked caption is a small text box; there are no posters on the owner's landing page above the fold.
- What's coming tonight, unless it's within a day.

**Flow**
- Needs you items link to Activity, a different page with a different layout, instead of being fixable in place.
- "Open activity" appears twice.

## Discover

*Screenshots: `discover.webp`, phone shots.*

**What's wrong**
- Above the fold on desktop: an eyebrow ("◆ H · NO LIMIT"), a giant "DISCOVER", a search field, tabs and half a spotlight. No poster is visible until you scroll. The page's subject is the last thing on it.
- "Play on Plex" and "Add" were the same brass. **[53]** (v0.2.6 is fixing the colour.)
- Every poster has a full-width button under it, so a row is as much button as artwork, and on a phone the brass Add buttons outweigh the posters (see `4-discover-row.png`).
- The poster's title is set in a dark glass bar across the artwork *and* the corner tag sits on it: two overlays per card.
- The spotlight's controls sit in their own bar under the slide (a v0.2.4 fix for overlap), so the hero is three stacked bands.
- Row titles are display type in capitals at 20–24 px; with nine or more rows the page shouts.

**What's missing**
- A preview on hover or tap: you must open the dialog to learn anything beyond year and rating.
- Studios, networks, collections and people as ways in.
- A profile choice on Add. **[56]**
- Trailers.

**Flow**
- Detail is a 960 px dialog over the page (good: it keeps your place), but its address isn't a page, and titles you own send you on to a second, different page ("Open").

## Films, Series and Music lists

*Screenshots: phone shot of Films; Series and Music from source.*

**What's wrong**
- Each opens with the F1 banner, then a breadcrumb ("LIBRARY / FILMS"), a display title, a strip of stat tiles, a filter row, then one grid of everything. The first actual library poster is below the fold on desktop and three screens down on a phone.
- The stat tiles (Titles, Wanted, Arriving, Upcoming) wrapped 3 + 1 with an empty grey block. **[54]** (v0.2.6 is fixing the wrap; the tiles themselves are the problem: they are counts, shown as the page's main feature.)
- The banner's only action for an owned film is "Details"; Play is missing from the banner on a phone in the screenshot.
- The grid is alphabetical by default. 416 posters in A–Z order answers "do I have X?", which ⌘K answers better, and never answers "what's new?".
- Table view needs 1080 px and scrolls sideways inside its own region below that.
- Music uses the same template with square art; the artist page then switches to a different layout again (album picker plus a track compare panel).

**What's missing**
- Rows by reason: just arrived, in flight, wanted, recently upgraded, by genre, by collection.
- Any way to browse by person, studio or collection.

**Flow**
- Filters fold into a sheet on a phone (good, keep). On desktop they are seven controls in a row before any content.
- "Search all wanted" is a brass primary button on a page whose primary purpose is browsing.

## Film page

*Screenshot: `film.webp`.*

**What's wrong** **[F24]**
- The title ("NORTHLIGHT") is so large it runs under the On-disk gauge panel; the last letter is hidden. Title size doesn't respond to length.
- Breadcrumb in 12 px mono, lower case, directly on artwork: near invisible on a real backdrop.
- The meta line (year · genre · runtime · certificate · status) is 13 px mono in the same colour as everything else.
- Three equal outlined buttons (Search releases, Automatic search, Edit). There is no primary action, and on this page for an owned film **Play isn't among them** in the screenshot.
- The On-disk panel is mostly a dial whose needle says "Remux-2160p". The label overlaps the dial's arc. Under it: size, score, group in 11 px mono.
- The size reads "2.1 MB" for a remux in the fixture (a fixture artefact, but it shows nobody looks at this panel).
- The info strip is seven equal boxes (Profile, Minimum score, Delay profile, Path, Last search, Available, Subtitles) and an empty grey block filling the row. Settings facts and title facts have equal weight. The path is broken mid-word across three lines.
- "INTERACTIVE SEARCH" is the first full-width section under the hero: the admin's tool is the page's main content, for a film that is already on disk with its cutoff met.
- On a phone, History wrapped a letter at a time (fixed in v0.2.4), and Subtitles shows two "WANTED" rows with "No subtitle provider is set up" repeated instead of said once.

**What's missing** **[F24]**
- Cast and crew.
- The file: resolution, source, codec, HDR or Dolby Vision, audio format and channels, languages, file name, the date and indexer it came from.
- Release dates (cinema, digital, disc), studio, original language, collection, links.
- More like this.
- **Found while auditing:** the "your copy" facts are **not in the database yet** for most files. `media_files.mediainfo_json` is written as `{}` by the film and episode importers (`internal/importer/importer.go:474`, `series.go:385`). Files migrated from Radarr carry Radarr's own shape; files the subtitle service has probed carry a third shape. The F24 panel needs a video probe at import, one stored shape and a backfill job. See `plan.md`, v0.3.1.
- TMDB crew isn't fetched either: `tmdb.Credits` keeps the cast only.

**Flow**
- Order today: hero → settings boxes → interactive search → subtitles → history. Order wanted: hero → your copy → cast → details → (admin tools, collapsed).

## Series page

*From source and the owner's screenshots described in F24.*

**What's wrong** **[F24]**
- The same hero problems as the film page.
- The season switcher is a segmented strip of 13 px mono buttons ("Specials · 0/46 | S1 · 20/20 | …") in document order, so **Specials comes first**; with many seasons it wraps into a block of identical cells. It's a `tablist` visually indistinguishable from a row of stats.
- Above the episode table is an unlabelled strip of coloured slivers, one per episode (`aria-hidden`): colour alone, no legend.
- The episode list is a seven-column table with a 700 px minimum width; on a phone it scrolls sideways. Episodes show quality only.
- The Coverage gauge (100/100) repeats what the season tabs say.
- "Search missing" dims when nothing is missing, with no reason given.
- History says nothing has happened for a series imported from Sonarr.
- The info strip repeats the film page's equal boxes with three more (Season packs, Airs, Type).

**What's missing**
- Episode stills and synopses, per-episode file facts, cast, next-episode prominence, network and air facts as readable text.

**Flow**
- To check one episode's file you read across a table; to change season you find a strip that doesn't look like a control.

## Artist and album pages

*From source.*

- A third detail layout: hero with a "Discography coverage" gauge, an album picker of square buttons, a "Selected album" panel with a "Tracks on disk" gauge, an edition select, a track compare table, then album search.
- The same hero legibility and equal-weight problems.
- It works, and music is the smallest library. It should move to the same page skeleton as films and series, last.

## Forecast

*Screenshot: `forecast.webp`.*

**What's wrong**
- A 7 × 3 grid that is mostly empty cells in a typical week (in the fixture, 4 cards in 21 cells). The lane column ("Series · 1 episode") repeats what the cards say.
- Cards are text-only in 11–12 px mono, with a coloured square or ring as the kind marker: five different symbols in the legend, one of which is a colour-filled square distinguished from another by colour.
- The stat tiles (Arrivals 4 · Storm warnings 1 · Next —) sit beside the title.
- Storm warnings, the feature that makes this page worth having, are below the grid.

**What's missing**
- Posters. This is the one page about anticipation and it has no artwork.

**Flow**
- The phone agenda (v0.2.4) is better than the desktop grid: days with nothing collapse to one line. The desktop should learn from it.

## Activity

*From source.*

**What's wrong**
- Header gauges (Throughput and others), then a "Pipeline" band, then Queue as a sortable table with a sub-list "Held by delay profiles", then Needs you, then History. **Needs you is third** again.
- Queue rows are dense mono: release name, client, indexer, size, speed, ETA, score. The release name, the least readable string in the app, is the row's main text; the title is secondary.
- State words differ from the harbour board's (Activity says downloading, importing, stalled; the board says At sea, Unloading, Delayed).

**What's missing**
- The poster. Nothing on this page looks like the thing it's about.
- A plain "what happened and what to do" for each Needs you card beyond the title and buttons.

## Requests

*From source.*

**What's wrong**
- Opens with three gauges (Pending, In progress, Available): counts as dials.
- Pending cards use 28 px display type for the title, then a "Grab with profile" select and a note field always open, so one pending request fills most of a screen.
- Quotas are a section of per-user rows with small dials; Users is a table at the bottom, duplicating Settings · Users.
- The member's view ("My requests") is a plain list with no artwork.

**Flow**
- Approving is the owner's most frequent household action and takes a page visit. It should be doable from the notification, from Home and from the card, in one tap, with "Approve with…" behind a ▾ (the same split as Add).

## Indexers and Settings · Indexers

*From source.*

**What's wrong**
- Two pages called Indexers: the System one (health, FlareSolverr, clients, storm advice) and Settings · Indexers (settings, feeds). Profiles is likewise both a sidebar entry and a Settings tab (item 4's history).
- Four gauges across the top (Online, Median response, Success · 24 h, Grabs today), then a health table with spark bars, then three panels of different shapes.
- "3/5" in the sidebar and "3 of 5 … ▲ 2 resting or failing" on the Overview and the gauge here: three renderings of one fact.
- Download clients appear here as well as in Settings · Connections.

**What's missing**
- A sentence at the top: "3 of 5 indexers are answering. Breakwater is resting until 14:20; Pier is switched off."

## Profiles

*From source.*

- The score preview band is the best explanation of the decision engine in the app and should be kept as is in substance.
- The page is long: profile cards, the editor, Defaults, custom formats, metadata profiles, delay profiles, each a different layout. It needs a left-hand section list and one editor pattern.

## Settings (Media, Connections, Notifications, Users, General)

*From source.*

**What's wrong**
- Seven tabs across the top; on a phone they scroll sideways and the current one can be off-screen.
- Sections are headed with 20 px uppercase display type; fields are labelled in 11 px mono capitals; help text is mono. A settings page reads like a console.
- Long single columns (General is about 500 lines of form: server, security, scheduler, metadata, interface, updates) with no in-page navigation.
- Some pages save per field, some per section, some with a page-level Save; the rule isn't visible.
- Connections cards show a live readout, a test button, mapping details and a form at once.

**What's missing**
- A search over settings (⌘K reaches pages, not fields).
- "What does this do?" in a sentence under each field, in the body font.

## System

*From source.*

- Opens with resource dials (CPU, memory, DB, queue). Health checks, the thing you came for when the sidebar says "System 2", are below them.
- Backups, off-site copies, logs and About are stacked on one long page.

## Users, a user's page and Account

*From source.*

- The user page is the longest form in the app (about 900 lines): quota dials, Pages, permissions, allowed profiles, history, linked accounts, danger zone.
- Quota dials are a good use of a dial (a quantity with a limit).

## Setup, Import and Sign-in

*From source.*

- Full-screen, no sidebar, used once. The wizard rail and the import review are clear and carry the brand well.
- **Leave their structure alone** in F25; they pick up the new type scale and buttons for free.

## Loading, empty and error states

- Skeletons exist for poster grids and Discover rows; most other pages show nothing, then everything.
- `ErrorPanel` is consistent and says what to do. Keep it.
- Empty states vary: some are a sentence, some a panel, the D2 Empty screen is a full design used once.
- Pages change with a hard cut. Nothing connects the poster you pressed to the page that opens.

## Accessibility as it stands

**Good, and to be kept:**
- real buttons, links, labels and tables; a skip link; `aria-current`; focus rings;
- the v0.2.4 phone guards (no sideways scroll, no overlaps, 44 px targets) in CI;
- a contrast test over the token pairs (`web/src/styles/contrast.test.ts`);
- reduced motion and the owner's Animate switch.

**Weak:**
- Contrast is tested token-on-token, **not text-on-artwork**. That's where it fails. **[F24]**
- 11 px mono capitals with 0.14 em tracking are within the contrast rule and still hard to read, especially for help text and values.
- The episode strip and the Forecast legend lean on colour.
- Headings: several pages jump from `h1` to display-styled `h2`s that look the same size as each other and as the `h3`s under them.

## What to keep

The re-work is a re-ordering more than a replacement. These are right and stay:
- the palette, the brass, the galleon and the wordmark;
- the storm vocabulary and the nautical words on the harbour board;
- symbol-and-word statuses;
- the dial for quantities with a limit: disk, quotas, the pressure barometer (smaller), custom-format score;
- the score preview band and the rejection reasons in interactive search;
- the Filters sheet, the phone agenda, the Discover dialog's per-season asking;
- every e2e guard added in v0.2.4.
