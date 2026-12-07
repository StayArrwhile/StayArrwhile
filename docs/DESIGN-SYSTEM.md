# StayArrwhile — design system (D2 · Barometer Cinematic, version 2 from v0.3.0)

> **Version 2 (F25) is complete as of v0.3.3.** The owner approved a re-work of the whole interface on 26 Nov 2026: `docs/design/f25/` (the proposal: open `docs/design/f25/proposal/index.html`). It was built in three releases. **v0.3.0 moved the shell, Home for the household, Discover and Films, Series and Music. v0.3.2 moved the title pages** (one page per film or series, with the person and collection pages and the "Add with…" dialog). **v0.3.3 moved the rest:** the owner's Home, the status tray, Activity, Requests, Indexers (with the Add indexer picker), Profiles, every settings page, System, Coming up and the artist page (§11). Setup, Import and Sign-in keep D2's structure with version 2's calmer type. §4 and §6 below describe D2 and are **superseded** for every moved screen.
>
> **How the two live together.** Version 2's tokens, type utilities and primitives are added beside D2's; nothing of D2's was renamed or removed. A screen moves over whole: nothing is half old and half new inside one screen. In this document, "version 2" marks what a moved screen uses; everything else is D2 and still correct for the screens that haven't moved.
>
> **What stays (decision 2):** the palette, brass, the galleon (since F28, the anchored sofa), the sea words (Docked, At sea, Unloading, Delayed), storm warnings, ● ◐ ○ ▲ ✕ with a word, and dials where something has a limit. **What changes:** softer corners, calmer type (mono only for what a machine wrote), fewer dials that only show a count, and artwork first with the instruments beside it.

Chosen 20 Nov 2026. The reference screens are in `docs/design/reference/D2<Screen>.dc.html`. You can also view them rendered with `node tools/design-viewer/serve.mjs`, then `/view/D2<Screen>`. Starter token files are in `docs/design/tokens.css`, which holds the CSS variables and the Tailwind v4 `@theme` mapping.

**The idea:** an instrument panel laid over a cinema screen.
- **Big, artwork-led pages** (Overview, Series, Film, Artist) open with a full-width backdrop. Instruments sit on top of it in dark glass panels.
- **Admin pages** (Activity, Requests, Indexers, Profiles, Settings) keep the same tokens. They swap the backdrop for dense hairline grids.

## 1. Colour tokens
| Token | Hex | Use |
|---|---|---|
| `--bg` | #0A0F0E | Page background |
| `--sidebar` | #070B0A | Sidebar |
| `--panel` | #111815 | Cards, tables, panels |
| `--panel-active` | #18211D | Selected row/nav item, hover |
| `--dial-face` | #0C1211 | Inside of gauges |
| `--line` | #26332D | Hairlines, table rules, 1 px grid seams |
| `--line-strong` | #3A4A42 | Control borders, focus-adjacent lines |
| `--text` | #ECE7DA | Primary text (warm off-white) |
| `--text-2` | #B9C2B8 | Secondary text |
| `--muted` | #8C9A90 | Labels, metadata (passes 4.5:1 on `--bg` and `--panel`) |
| `--brass` | #E8B04B | Primary accent: primary buttons, needles, active nav, cutoff markers |
| `--brass-ink` | #1A1204 | Text on brass |
| `--brass-light` | #F6D089 | Brass hover |
| `--teal` | #6FD6C8 | Live readouts, progress, "in motion" |
| `--ok` | #8FD99B | On disk, healthy, approved |
| `--warn` | #FF9B54 | Wanted, at risk, slow |
| `--error` | #FF7A6B | Failed, rate-limited, blocked |
| `--glass` | rgba(10,15,14,0.86) | Panels over backdrops, with a 1 px `--line` border; no heavy blur |
| `--play` | #ECE7DA | Play on Plex / Jellyfin only (v0.2.6): cream, the same as `--text`. Never an accent, so it stays distinct from Add under every accent |
| `--play-ink` | #0A0F0E | Text on `--play` (the same as `--bg`) |
| `--play-light` / `--play-press` | #FFFAF0 / #D6D0C2 | Play hover / pressed; `--play-ink` is over 4.5:1 on both |

### Version 2 additions (v0.3.0)
| Token | Value | Use |
|---|---|---|
| `--raised` | #1D2823 | Sheets, menus, preview cards: one step above `--panel-active` |
| `--brass-wash` | brass at 12% | A selected item's ground (The bridge's button while you are on it). Never under text that needs it for contrast |
| `--teal-wash` | teal at 12% | Reserved for "moving" grounds (v0.3.2's next-episode strip) |
| `--overlay` | rgba(4,7,6,0.74) | Behind a sheet or dialog |
| `--scrim-strong` | rgba(10,15,14,0.82) | **The surface for anything written on artwork**: chips, badges, buttons, the slide counter |
| `--scrim-soft` | rgba(10,15,14,0.62) | Display titles only (large type). Nothing uses it for small text; a test keeps it so |
| `--scrim-left` | a gradient, strong to 44%, clear by 84% | A hero from 900 px, where the words are on the left |
| `--scrim-up` | a gradient rising from the bottom | A hero below 900 px, where the words are at the bottom |
| `--scrim-bottom`, `--scrim-top`, `--scrim-bar` | gradients | The hero's fade into the page; the band under the top bar while it is clear |
| Play | `--play` and its ink, as in v0.2.6 | Version 2 uses v0.2.6's Play tokens. The proposal's `--cream` was not added |

**Text on artwork (version 2).** Text on a picture only ever sits on a scrim token. `web/src/styles/contrast.test.ts` checks each against the worst case, pure white artwork: the strong scrim gives `--text` 9.3:1 and `--text-2` 6.3:1 and holds every status colour at 4.5:1; the side scrim holds a hero's words across the left 52% they keep to; `--muted` never sits on artwork (3.9:1 even on the strong scrim). `web/e2e/v030-browse.spec.ts` measures the same on screen, with every backdrop swapped for white.

**Colour roles (version 2).** Brass means "do this" (Add, Ask, Approve, the current tab): one brass button a view. Cream means "watch this" (Play). Teal means "moving". Green, orange and red are status, always with a symbol and a word.

**Status rule:** never use colour on its own. Every status also carries a symbol and a word:
- ● on disk / healthy (ok)
- ◐ or a segmented bar for in progress (teal)
- ○ monitored / upcoming (muted)
- ▲ wanted / at risk (warn)
- ✕ failed (error)

**Artwork:** posters and backdrops are the main source of saturated colour. Real builds use TMDB and MusicBrainz art. The CSS geometry in the mockups is a placeholder only.

## 2. Typography
| Role | Font | Settings |
|---|---|---|
| Display (page titles, hero titles) | Archivo, width 112–125% (`font-stretch`), weight 800, UPPERCASE | 64–108 px hero, 44–52 px page title; tracking 0–0.04em |
| Section titles | Archivo, 112% width, 700–800, uppercase | 20–24 px |
| UI text | Instrument Sans 400–700 | 13–18 px (body 14–15) |
| Labels | IBM Plex Mono 500, UPPERCASE, tracking 0.14em | 11–12 px |
| Readouts | IBM Plex Mono 500–600, tabular numerals | 22–44 px big figures; 12–13 px in tables |

### Version 2 type (v0.3.0)
The three families stay; each gets one job. Archivo (wide, capitals) only for hero and page titles. Instrument Sans for everything you read, labels included. IBM Plex Mono only for numbers that tick and strings a machine wrote (paths, file names, release names).

| Role | Utility | Looks like | Used for |
|---|---|---|---|
| Hero title | `t-hero` (`HeroTitle`) | Archivo 800, 112% wide, capitals; 64, 52 or 40 px by the title's length (36, 32 or 26 on a phone) | One per hero |
| Page title | `t-page` | Archivo 800, 112% wide, capitals, 34 px | Pages without a hero title |
| Section | `t-section` | Archivo 650, normal width, **sentence case**, 20 px | Row and section headings |
| Lead | `t-lead` | Instrument Sans 17 px / 1.5 | The sentence that opens a page (`Lede`); a synopsis |
| Body, small | `t-body`, `t-small` | 15 px; 13 px in `--text-2` | Everything you read; secondary lines |
| Label | `t-label` | Instrument Sans 600, 12 px, **never capitals** | Above a value; a group's name |
| Readout | `t-readout` | IBM Plex Mono 500, 13 px, tabular | Live numbers, the slide counter, the clock in the status tray |

D2's `type-display`, `type-section` and `type-label` stay for the screens that haven't moved, and go with the last of them (v0.3.3). The proposal named the new utilities `type-*`; they are `t-*` so the two sets can't be mistaken for each other.

Google Fonts: `Archivo:wdth,wght@62..125,400..900`, `Instrument+Sans:wght@400;500;600;700`, `IBM+Plex+Mono:wght@400;500;600`. Self-host them in the build.

## 3. Space, shape, layout
- 8 px base grid. Page gutters are 32 px and section gaps 32–40 px.
- Radius: 4 px for panels, controls and posters; 2 px for pills and switches; circles for dials. The look is square and engineered.
- The sidebar is 232 px wide. It holds the wordmark (lowercase "stay" + brass italic "arr" + "while" with a brass anchor for the i, F28), grouped navigation with mono counts, and a disk meter at the bottom.
- The command bar at the top holds ⌘K search and small live readouts (throughput, queue).
- Content uses a fluid width. Below about 900 px the sidebar collapses. The phone layout has its own bottom tabs.
- Hairline grids are 1 px gaps over a `--line` background. Use them in place of shadows. There are no gradient washes, except the dark fade at the bottom of a hero for legibility.

### Version 2 shape, space and motion (v0.3.0)
- **Corners:** `rounded-chip` 4 px (status pills, chips, badges: square shoulders stay), `rounded-control` 6 px (buttons, fields, nav items), `rounded-card` 8 px (posters, cards, panels), `rounded-sheet` 14 px (sheets, dialogs, preview cards). D2's `rounded-md` (4 px) and `rounded-sm` (2 px) stay for D2 screens. `buttonClass` keeps 4 px unless it is given `rounded-control`.
- **Gutter:** `--gut` (the `gut` utility): 16 px on a phone, 24 from 640 px, 40 from 900 px. Rows on a browse page sit `--row-gap` apart (26 px, 36 from 640 px).
- **The frame:** a top bar `--topbar-h` tall (56 px, 64 from 640 px) for everyone, in place of the 232 px sidebar; The bridge's side list (248 px) on the admin pages only, from 900 px; the phone's tab bar `--tabbar-h` tall plus the safe-area inset.
- **Breakpoints:** 640 px (`phone:`, bottom tabs below it), 900 px (`wide:`, the bridge's side list and a hero's side scrim from it), 1120 px (`bar:`, the search box's words and the wordmark).
- **Hairline grids** stay for real tables. Facts are no longer dealt into equal boxes: Films and Series open with a sentence, not stat tiles.
- **Motion: four movements, one set of timings.** Each tells you something: where a page came from, that a picture is alive, what you are pointing at, that content is on its way. Nothing plays video or moves when you scroll.

  | Token | Value | Used for | With motion off |
  |---|---|---|---|
  | `--dur-quick` | 120 ms | A press, a colour, a switch | Instant |
  | `--dur-move` | 220 ms | The focus lift, menus, sheets, a row fading in | Instant |
  | `--dur-page` | 380 ms | Poster to page and back (View Transitions) | A plain cut |
  | `--dur-pan` | 28 s | A hero's drift, one way; it holds while pointed at or focused | A still picture |
  | `--dur-shimmer` | 1.6 s | Skeletons | Still |
  | `--rest-preview` | 350 ms | How long the pointer rests before a preview opens | Unchanged |
  | `--lift` | 1.04 | How much a pointed-at poster grows, with the brass ring | The ring only |
  | `--ease-out`, `--ease-in-out` | cubic-beziers | Things arriving; the pan | |

  All of it is off under `prefers-reduced-motion` and with Settings · General · Animate off (`:root[data-motion='off']`). Poster to page uses the browser's View Transitions: the root cross-fades and one named element, the poster, moves. No transition types (Firefox has none) and no library. `useViewTransition` never starts one when motion is off, and a browser without the API gets a cut. Dial needles keep their Motion springs.

## 4. Components (with the screen to copy from)

> **Superseded (v0.3.3)** for every screen but Setup, Import and Sign-in: use the version 2 primitives below and in §11. Kept for those three, and as the record of D2.
- **Hero backdrop + glass instruments.** Full width and about 520–640 px tall. The title sits bottom-left. The glass panel on the right holds 2–4 readouts. → Overview, Series, Film, Artist
- **Dial gauge.** Conic arc on a `--dial-face` circle, 11 tick marks, a brass needle (2 px, rotated from −135° to +135°) and a hub. The value appears below the dial in Plex Mono. Animate the needle with a spring in Framer Motion. → Overview gauges strip, User quotas
- **Barometer dial ("library pressure").** A large dial comparing wanted against on disk. → Overview hero
- **24-hour dial.** A clock-face arc used for schedules, e.g. quiet hours. → Notifications
- **Segmented progress.** 10–20 segments: teal when filled, `--line` when empty. Used on posters, in queues and on the phone. → Activity, Films
- **Poster card.** 176×264 with a 4 px radius and a dark glass title bar. Overlays:
  - segmented progress (downloading)
  - ▲ WANTED tag (warn)
  - REQ · NAME tag (requests)
  
  Shown in horizontal rails or a grid. → Overview, Films
- **Status pill.** 2 px radius, 1 px border in the status colour, with symbol and word.
- **Data table.** `--panel` background, mono uppercase column headers, `--line` row rules, numbers right-aligned in mono, and an `overflow-x` wrapper. → Film release search, Indexers, Series episodes
- **Release search row.** Shows indexer, size, age, peers/grabs, quality, custom-format score (with a dial or bar) and the rejection reasons in warn/error. The recommended release is outlined in brass. → Film
- **Score preview band.** The release name is split into tokens, each matched to a custom format with its score. A dial and a verdict update live from the profile editor. → Profiles
- **Token template editor + live preview.** Naming patterns built from token chips, with the resulting path shown live. → Settings
- **Connection instrument card.** A glass card for a server or client showing status, live speed or latency, a test button with a tested state, and mapping details. → Connections, Import
- **Event × channel matrix.** A grid of switches with a count readout. → Notifications
- **Wizard step rail.** Numbered steps with completed / current / upcoming states, Back/Next buttons, and a progress dial. → Setup
- **"Needs you" / storm-warning card.** A warn-tinted panel with a one-line problem, a short explanation, a primary fix button and a secondary option. → Activity, Forecast, Import conflicts
- **Empty state.** A calm hero with idle gauges, outline poster placeholders and 2–3 clear first actions. → Empty
- **Forecast lanes.** Seven day columns crossed with lanes for series, films and music, with release cards inside. → Forecast
- **Controls.** Square switches (2 px radius, brass when on), selects, number steppers, underline tabs, brass primary buttons, outlined secondary buttons. Targets are at least 40 px on desktop and 44 px on phone.
- **Buttons (v0.2.6).** One `Button` / `LinkButton` primitive (`buttonClass` for router links), by variant:
  - `primary`: brass fill, brass-ink text. Add, Ask, Save and other "get it / do it" actions.
  - `play`: cream fill (`--play`), dark text (`--play-ink`) and the ▶ mark. Only Play on Plex / Jellyfin (`PlayButton`), wherever it appears. Lighter on hover, darker when pressed, with the usual 2 px focus ring.
  - `secondary` (outlined: Details, Asked and Me too with their ✓; there is no "Open" since v0.3.2, when Details became the way to every title's one page), `quiet`, `outline-brass` and `danger`.
  - Watch and get must never look alike: Play is never brass, and Add is never cream.
- **Stat tiles (v0.2.6).** `StatTiles`, beside a page title (Films, Series, Forecast): two columns on a phone (an odd last tile spans the row) and one row from 640 px. Info strips (a title page's facts, Activity's pipeline, System's About and dials) are hairline strips whose cells grow to fill each row. Neither ever leaves an empty `--line` cell; `[data-tiles]` marks them for the e2e check.
- **Section icons (v0.2.6).** "Clean classic": 24 px grid, 2 px rounded line, no fills, `currentColor`, decorative (`aria-hidden`, always beside the word). One per section, everywhere it is named: the sidebar and phone menu (18 px, brass for the current page), the phone tabs (22 px), ⌘K's "Go to" and the page header (18 px, brass, before the eyebrow).

  | Section | Icon | Section | Icon |
  |---|---|---|---|
  | Overview | house | Activity | pulse line |
  | Discover | sparkles | Requests | inbox tray |
  | Films | film frame | Indexers | radar |
  | Series | TV with an aerial | Profiles | three sliders |
  | Music | two notes | Settings | gear |
  | Forecast | calendar, one day marked | System | two server units |

  Sidebar statuses sit on the right, after the count, as a small bordered badge with a symbol and a word (Activity "● 3", Indexers "▲ 1 down" (in place of "2/3", which crowds the label), System "▲ 2"), and a screen reader hears the words ("3 in progress"). No dots on the left.
- **⌘K palette.** Results grouped as in library / add new / actions, with a preview panel that has add options. → Search
- **Viewer mode.** A toggle that hides the admin instruments. The phone screen is the household view. → Overview, Phone

### Version 2 primitives (v0.3.0), in `web/src/components/v2`
Each has a story (Storybook: "Version 2/Shell", "Version 2/Browse") and tests (`v2.test.tsx`).

- **`TopBar`.** Home, the pages this person may open, one search button (the palette; Ctrl K does the same), the status chip, The bridge, the account. `clear` over a hero (on the `--scrim-bar` band), `glass` after 20 px of scroll, `solid` on pages without a hero. The current page has a brass underline and `aria-current`. On a phone it is the title, search and the avatar.
- **`StatusChip` and its tray.** "◐ 4 at sea · ▲ 3 need you" for owners and admins, on every page, in place of the clock and RSS readout; "● Calm" when nothing is going on. It opens a short tray of the same things as lines (`TrayLine`), each a link to where it is dealt with, with the clock and the next RSS run at the bottom. Since v0.3.3 the tray holds the same Needs you cards and flights as Home (§11).
- **`BridgeNav`.** The bridge's list: Now (Activity, Requests), Set up (Indexers, Connections, Profiles, Files and naming, Notifications, People, General), Health (System). Each entry has its v0.2.6 icon and, where there is something to say, a status as a symbol and words ("▲ 1 waiting"), never a bare number. `side` from 900 px; `sheet` between 640 and 899 px, where "The bridge" in the bar opens it in a `Sheet`.
- **`TabBar` and `MoreSheet`.** The phone's navigation. Owners and admins: Home, Discover, Library, Activity, More. The household: Home, then Discover, Library, Requests and Coming up as allowed (five at most, so they never need More). More is a sheet from the bottom with Requests, Coming up, the bridge's pages and the account.
- **`Sheet`.** A Radix dialog on `--raised`: from the bottom (a phone), down the side (a computer) or in the middle (a title over a row). Escape closes it and focus goes back to whatever opened it.
- **`Hero` and `HeroTitle`** (replace `HeroBackdrop` and `GlassPanel` on moved screens). Artwork edge to edge, the words bottom left on a scrim, the slow pan, the title scaled by its length, optional logo art (from v0.3.2). Three heights: tall, short (Discover's spotlight, a member's Home), banner (the library pages). The title is never larger than fits its longest word on one line of its column, and a hero grows taller rather than let its words slide under the top bar.
- **`Row` and `Rail`.** A row is a sentence-case heading, an optional note and "See all", and its content. A rail is one tab stop: Left and Right move along it, Home and End jump to its ends, Tab moves to the next row. It bleeds to the screen's edge, so a part-shown card says there is more.
- **`PosterCard` version 2, `StillCard`, `Badge`, `Chip`.** The artwork with one corner badge (a symbol and a word, on the strong scrim), the title and a line of facts under it, and no button. 168 px wide (104 on a phone); square for music; 16:9 for a still. Its name is what it shows, in reading order (title, badge, facts), then a word or two only a screen reader gets: "Fathom, Out 26 Nov, 2026 · ★ 7.1, film". Every word on the card is in its name (WCAG 2.5.3), so it can be opened by voice; in the page the title comes before the artwork.
- **`TypeTile`.** A studio or network as its name in display type. No logos.
- **`PreviewCard`.** Opens under a poster the pointer has rested on for 350 ms, or that has keyboard focus (at once): the facts, where it stands, the one action and Details. Leaving closes it; Escape closes it; Down moves into it. Never on touch. Nothing is only here: everything is also on the title's page.
- **`PeekSheet`.** The preview card for a touch screen: a tap on a poster brings it up from the bottom.
- **`Skeleton`.** The shape of what is coming (card, square, still, tile, row, hero, text), with a slow shimmer.
- **`Lede`.** The sentence that opens a page ("416 films. 4 are wanted, 1 is at sea and 2 aren't out yet.").
- **`SegmentedControl`.** A few choices side by side; the chosen one has a brass underline as well as its surface. Buttons (`aria-pressed`) for a choice on the page, links (`aria-current`) when each choice has its own address.
- **Buttons.** Two more variants of `buttonClass`: `onart` (on the strong scrim, for artwork) and `ghost` (no box until pointed at). One primary button a view: Play is cream, Add and Ask are brass, Details is quiet.
- **Kept as they are:** `Dial`, `SegmentedProgress`, `StatusPill`, `DataTable`, `ScoreBand`, `TokenTemplateEditor`, `WizardRail`, `ConnectionCard`. **Retired in v0.3.3:** the stat-tile strip and `CommandBar`; `HeroBackdrop` and `GlassPanel` stay only on Setup, Import and Sign-in (§11). **Gone in v0.3.0:** the sidebar, the phone drawer, the settings tab bar (`SettingsNav`).

### Version 2 primitives (v0.3.2: the title pages), in `web/src/components/v2`
Each has a story (Storybook: "Version 2/Title") and tests (`title.test.tsx`).

- **`Pill`.** A status on a version 2 screen: a symbol and words in the status colour, with a hairline in the same colour, in the reading face and sentence case. `onArt` stands it on the strong scrim. D2's `StatusPill` (mono capitals) stays for D2 screens.
- **`TitleLockup` and `MetaChips`.** A title on its page. The name in display type, scaled to its length and never broken inside a word; or TMDB's logo art, when the server found one in the interface language whose ink reads on a dark ground (it stands on the hero's own scrim, with no plate, and the heading keeps the name for screen readers). The facts under it are chips on the strong scrim; empty ones are left out.
- **`Hero`** gains a `poster` (beside the words from 900 px, inside the left of the picture where the scrim is strong) and a `back` chip (top left, under the bar).
- **`PageTabs`.** A page's tabs as a nav of links, each with its own address; the current one has a brass underline and `aria-current`. A hairline sets the owner's tools apart. It scrolls sideways inside itself on a narrow screen.
- **`CopyPanel` and `FactChips`.** "Your copy": the verdict in words ("Cutoff met"), the one small dial that stays (the score against the profile's cutoff), what the file is as chips, then a short list. Mono only for the file's name and its folder, which has a Copy button. A file that hasn't been read says where its facts are from ("From the release name"); what isn't known is left out, never guessed.
- **`CastRow` and `PersonCard`.** Faces on a rail, in the order given (the page puts the director first). Each card is one link to that person's page, named by its own words.
- **`DetailsList` and `QuietGroup`.** Details as a list you can read: a label and its value on a line. The quiet group is a panel with smaller, dimmer values, for how the app handles the title.
- **`SeasonPicker`.** Each season is a card with its name, a count in words and a progress line; the current one is outlined in brass. A tab list: Left and Right move between seasons and choose them, Home and End jump to the ends, and the episode list is its panel. Arrows step through; from seven seasons there is also a "Season…" menu (a native select). The page orders them, Specials last. On a phone the cards swipe.
- **`EpisodeRow`.** A still, the number and title, the date, where it stands as a `Pill`, and what the file is as chips. The row is a button that opens the synopsis and the file's facts; a control at its end (search for this episode) sits outside the button. On a phone the status and chips move under the words; nothing scrolls sideways.
- **`NextEpisode`.** First under a series' hero, on the "moving" ground (`--teal-wash`): when, which one, and what will happen to it. A quiet form says "Ended".
- **`Steps`.** A request's four steps (Asked, Approved, Found, Ready), each a tick or a ring and its word.
- **`CollectionBanner`.** "Part of a collection: The Northern Coast · 2 of 3 in the library", a link to the collection's list.
- **`SplitButton`.** One click does the usual thing with the defaults; the arrow beside it opens the choices. Two real buttons, each with its own name and target.
- **`Menu`.** "More" on a title's page: a Radix dropdown on `--raised`. What removes comes last, after a hairline; an item that can't do anything says why.
- **`SelectBox` and `SwitchLine`.** The fields of a version 2 dialog: a native select with its label in sentence case, and a switch whose whole line is the target, with "on" or "off" said in words and a note when it is locked.
- **`Sheet`** gains `narrow` (a dialog's width, 660 px), used by "Add with…" and "Remove from library…".

## 5. Accessibility rules
- Text contrast at least 4.5:1, including the small mono labels.
- Status shown with a symbol and word as well as colour.
- Real buttons, links, inputs and labels; `aria-label` on icon-only buttons; `aria-current` on the active nav item.
- Visible focus ring: 2 px brass outline, 2 px offset.
- Respect `prefers-reduced-motion`: needles jump instead of swinging, and rails don't auto-scroll.

Version 2 adds (v0.3.0):
- 4.5:1 for all text **including text on artwork**, which only ever sits on a scrim token.
- Arrow keys move along a row and Tab moves between rows, so 400 posters aren't 400 tab stops. Focus opens the preview. Escape and Back close sheets. Focus returns to the poster you came from.
- One `h1` a page (visually hidden where the bar already names the page), real `h2`s for rows.
- Reduced motion and the Animate switch turn off all four movements.

## 6. Screen inventory (reference files)

> **Superseded (v0.3.3):** the reference screens are D2's drawings. Version 2's reference is `docs/design/f25/proposal/` and §9 to §11; only Setup, Import and Sign-in still follow these files' structure.
All 21 D2 reference screens are drawn.

**Core screens (12):**
- D2Overview, D2Films, D2Series, D2Film (manual release search), D2Search (⌘K)
- D2Forecast, D2Activity, D2Requests, D2Indexers, D2Profiles (quality + custom formats)
- D2Artist, D2Phone (viewer)

**Setup, import, settings and system (9):**
- **D2Setup:** 6-step first-run wizard with Back/Next.
  - Owner sign-in can be local, Jellyfin or Plex.
  - Jellyfin, Plex and Emby are equal media-server choices, and more than one can be connected.
  - The setup dial fills as each step completes.
- **D2Import:** import review for the existing *arr apps (read-only), covering:
  - the six discovered apps
  - a "what comes over" readout
  - profile and root-folder mappings
  - four conflicts, each with a decision that updates the dry-run summary
- **D2Empty:** empty library after "start fresh", with idle gauges and three first actions.
- **D2Settings (Media management):** root-folder gauges, naming templates with a live filename preview, import behaviour, and a validation warning.
- **D2Connections:**
  - Jellyfin and Plex both connected as first-class media servers, with library mapping, refresh on import, and Plex watchlist sync. Emby is optional.
  - Download clients with a test button.
  - Remote path mappings and an add-connection picker.
- **D2Notifications:** channel cards, an event × channel matrix, a 24-hour quiet-hours dial with exceptions, and the weekly digest.
- **D2User (Sam):** quota dials, permissions, allowed profiles, request history, linked Jellyfin and Plex accounts, and a danger zone.
- **D2General:** server settings, security (sign-in methods, API key show/copy/regenerate), the scheduler table with interval steppers, metadata language and sources, and interface options (accent, motion, viewer default, 24-hour clock).
- **D2System:** health checks with fix links, running jobs, CPU/memory/DB/queue dials, the backups table with restore, a logs viewer with a level filter, and about-this-install.

**Consistency rules for the build.** The mockups drifted a little on these points; the build follows these rules:
- The wordmark is always the brand's (applied to every reference screen). Until v0.4.0 it was "Stay" + brass "Arr" + "while" in Archivo capitals. From F28 (built on main for v0.4.1) it is lowercase Fraunces outlines, "arr" in brass italic and the i of "while" a brass anchor, beside the sofa on its wave; its accessible name is "StayArrwhile". See docs/brand/README.md and DESIGN-DEVIATIONS "F28".
- The sidebar System group always includes Settings and System. The settings screens share one sub-navigation:
  - Media management
  - Connections
  - Notifications
  - Profiles
  - Indexers
  - Users
  - General
- Setup and Import are full-screen and have no sidebar.
- Placeholder data varies between mockups (e.g. Sam's request count). Treat all figures as illustrative.

## 7. Notes for the build (Tailwind / React)
- Map the tokens in §1 to CSS variables and expose them through the Tailwind theme (`colors.brass`, `colors.teal`, …).
- Build these primitives first, with Storybook-style stories. Every screen is made from them.
  - `Dial`, `SegmentedProgress`, `PosterCard`, `StatusPill`
  - `GlassPanel`, `HeroBackdrop`, `DataTable`, `ScoreBand`
  - `ConnectionCard`, `TokenTemplateEditor`, `WizardRail`
- In the mockups, the mono numbers in tables, posters and backdrops are placeholder data.

### Version 2 (v0.3.0)
- Tokens: `web/src/styles/tokens.css` holds D2's tokens and, under a "Version 2" heading in the same `:root`, the new ones, with the Tailwind `@theme` mapping (`bg-raised`, `bg-scrim-strong`, `rounded-card`, `shadow-lift`, the `bar:` breakpoint). The type utilities, the motion classes (`pan`, `lift`, `skel`, `arrive`, `rise`, `settle`) and the View Transition rules are in `index.css`.
- Primitives: `web/src/components/v2`, imported as `@/components/v2`. A moved screen imports from there; D2 screens keep `@/components/primitives`.
- Navigation is one model, `web/src/app/nav.ts`: the top bar's places, the bridge's groups, the phone's tabs. Page codes and addresses did not change; only labels did ("overview" is Home, "forecast" is Coming up).
- A hero page calls `useHeroTop()` so the bar sits clear over the artwork; every other page gets the bar's height as padding from the shell.
- A title opens over the page it was opened from and has its own address (`TitleLink`: the router keeps the page underneath and shows `/discover/title/film/123`; reloaded, that address is a full page).

## 8. Phone layout (v0.2.4)
Below 640 px is a phone: bottom tabs, one column. CI checks every route at 360 and 390 px, as the owner and as a household member (`web/e2e/v024-phone.spec.ts`, measured by `web/e2e/layout.ts`):
- **No sideways scroll.** The document is never wider than the screen. A wide table scrolls inside its own focusable region instead (`DataTable`, the Forecast grid from 640 px).
- **No overlapping controls.** No two visible buttons, links or fields cover each other (things scrolling under the fixed tab bar don't count).
- **44 × 44 px targets**, with at least 8 px between neighbours. From 640 px the rule is 40 px (`phone:min-h-10`).
- **Exceptions, and only these:**
  - a link inside a sentence (WCAG 2.5.8's inline exception);
  - a checkbox, radio or switch inside a `<label>`: the label's box is the target;
  - anything marked `data-target-exempt="<why>"`, with the reason in the attribute;
  - controls hidden until focused (the skip link), and the parts of a carousel scrolled out of view, aren't measured.
- **Patterns:** filters fold into a **Filters** sheet (`FilterBar`); a week becomes an **agenda** (Forecast); tables of events stack (date, status, quality, then the name on its own line); carousels show "3 of 10" instead of dots, in a bar under the slides; buttons under posters are the poster's width.
- **Safe areas:** `viewport-fit=cover`, and anything fixed to an edge (the tab bar, sheets) adds `env(safe-area-inset-*)`.

## 9. The shell and the browse screens (version 2, v0.3.0)
The reference for these is `docs/design/f25/proposal/` (Shell, Home, Discover, Films, Library, More), with the rulings in `docs/DESIGN-DEVIATIONS.md` (v0.3.0).

**Shell.** A top bar for everyone and The bridge behind one door (owners and admins): the bar's "The bridge" (a ship's wheel; tooltip "Settings and upkeep"; found in search under "settings", "manage" and "admin"). The bar shows only the pages the signed-in person may open, in this order: Home, Discover, Films, Series, Music, Requests (the household only: admins have it on the bridge), Coming up. Nothing in the navigation or a page title says Overview, Forecast or Manage.

**Home.** Everyone lands on it. The household's is their own: a hero (what they asked for that is ready, else the newest arrival they can watch), Ready for you, Your requests, New in the library (with a library page), then Discover's first rows (with Discover). The server builds it apart from the owner's (`GET /home`), so no Needs you, harbour board, instruments or other people's requests can be in it. The owner's Home is the D2 Overview inside the new shell until v0.3.3, with a "View as the household" switch top right under the bar.

**Discover.** A short spotlight; All · Films · Series; rows of posters with a full row on screen without scrolling at 1440 px; Studios and networks as type tiles after the second row; Browse by genre. No button under a poster and no search box of its own. A genre, a studio and a network each open a grid of posters.

**Films, Series, Music.** A shorter banner (Films and Series, from 640 px up; a phone opens on the rows), the title and one sentence, then the view switch: **Rows** (the default: Just docked, At sea and wanted, Next episodes as wide stills for Series, Recently upgraded, the top genres), **Grid** and, for Films, **Table**. Grid and Table are the A to Z views with every filter, sort and bulk action. Only the switch changes the remembered view: a filter, a sort or a state in the address shows the list without overwriting a remembered Rows. Status, Profile, Quality and Genre fold into the Filters sheet on a computer too, with the active ones as chips; Sort and the Title box stay in the toolbar. On a phone, Films · Series · Music sit across the top of one Library tab, which remembers the last one.

**A title** has one page since v0.3.2 (§10). Every poster, the library's included, opens it over the page it is on.

**Every other screen** moved in v0.3.3 (§11), except Setup, Import and Sign-in, which keep D2's structure with version 2's calmer type.

## 10. The title pages (version 2, v0.3.2)
The reference is `docs/design/f25/proposal/` (Film, Series, Add), `docs/design/f25/plan.md` (its "v0.3.1 · Title pages" section, released as v0.3.2) and field notes F24 and item 56, with the rulings in `docs/DESIGN-DEVIATIONS.md` (v0.3.2).

**One page per title.** A film or series has one address, by its TMDB id: `/title/film/812001`. It is the same page whether the library has it or not. From any poster it opens over the page you are on (a sheet; the address bar shows the title's address) and Back returns to the same place with focus on the same poster; opened directly or reloaded it is a full page. `/films/12`, `/series/7`, `/discover/title/film/812001` and `?title=film-812001` all redirect to it. Anyone with Discover may open any title; a title the library has is also open to whoever has that library page.

**The hero.** The backdrop edge to edge, the poster beside the words from 900 px, a Back chip, a status `Pill` in the harbour's words, the title (`TitleLockup`), a tagline from 900 px, and the facts as chips. **Exactly one primary action:** cream Play when there is a copy and a media server to play it on, else brass Add or Ask (a split button, §"Add with…"). Beside it, quiet on the strong scrim: Trailer ↗ (a link out to YouTube; the app never loads or embeds it), and for owners and admins ⋯ More (Search releases, Automatic search, Search subtitles, Edit, Refresh from TMDB, and last, set apart, Remove from library…). A library title with no copy has no Play and no Add, so owners and admins get "Search releases" outlined there. On a phone the actions are a bar that stays at the bottom, above the tab bar.

**The tabs** are links with their own addresses (`/title/film/812001/releases`); switching tabs replaces the history entry, so Back leaves the title in one step. A film: none for the household; Overview, then Releases · Subtitles · History for owners and admins. A series: Episodes · Cast and details for everyone, then the same three tools after a hairline. The tools exist only for a title the library has.

**A film's Overview**, in this order: the synopsis; **Your copy** (or **Where it stands** when there is no copy: not out yet, asked for with the request's steps, being looked for, at sea with its progress); **Cast and crew**, the director first, each face a link to that person's page; beside them from 900 px, the collection banner, **Details** (in cinemas, digital, on disc, studio, language, collection, links to TMDB and IMDb) and, for owners and admins, the quieter **How StayArrwhile handles it** with Edit; then More like this, for those with Discover.

**Your copy.** Anyone who may open Films sees the watching facts: resolution, source, codec, HDR, audio, languages, subtitles, size and length. Owners and admins also get the verdict against the profile, the score, the release group, when and where it was imported from, the file's name and its folder with Copy; the server leaves those out of its answer for everyone else. A member with Discover alone sees where the title stands instead. Facts come from the file itself; until it has been read they are from the release name, and the panel says so.

**A series' Episodes.** The next episode first (`NextEpisode`), then the `SeasonPicker` (opening on the newest season with an episode here or aired, never Specials unless that is all there is), then the season's `EpisodeRow`s. Owners and admins get "Search season N" beside the season's heading, or, when nothing is missing, the sentence "Nothing is missing from season 2, so there is nothing to search for" in place of a dimmed button. There is no coverage dial and no colour strip. A series that isn't in the library, or a viewer without the Series page, gets a plain list of seasons with what the library has of each.

**Status words** on these pages: ● Here, ◐ At sea 62%, ◐ Unloading, ▲ Wanted, ○ Airs tonight / In 7 days, ○ Not followed; on a hero, "In your library · cutoff met", "Wanted · not here yet", "Asked · waiting for a yes", "Out 26 Nov". History says "Imported from Sonarr on 21 Nov" for a title brought over from the old apps.

**Add with… (field notes item 56).** Add (or Ask, for accounts that aren't approved at once) is a `SplitButton` everywhere a title can be added: the spotlight, a preview card, a peek sheet, a title's page and search; Requests has "Approve with…" on the same dialog. **One click always uses Profiles · Defaults.** The arrow opens the dialog (a sheet on a phone): "What to get", a series' seasons as switches, locked when the library has them, plus Future seasons; and "How to get it", the quality profile (the default is marked), the folder with its free space, who to add it for, and for a film "Follow it", then "Start looking as soon as it's added" (off and locked, with "It will be listed but not looked for", when it isn't followed). A field with one choice isn't shown. The dialog opens on the last choice for that kind. The household gets the seasons, and the profile only when allowed several; with nothing to choose they get one plain Ask button. "Add it for" and the other choices in "How to get it" are refused by the API for anyone but owners and admins.

**A person** (`/person/:id`): a round photograph, what they are known for, a few lines clamped with More, then "In your library" as a row and the rest of their work as a grid. **A collection** (`/collection/:id`): its films in release order, as the usual posters. On Films, the **Collections** row lists the collections the library has two or more films of ("2 of 3", "All 2", with "films in the library" under the name; never "here", which means there is a file), the fullest first. A kids account, and an account without Discover, see only the titles they may: the server sends nothing else.

## 11. Home, the harbour and the bridge (version 2, v0.3.3)
The reference is `docs/design/f25/proposal/` (Home, Activity, Requests, Indexers), `docs/design/f25/plan.md` (its "v0.3.2 · Home, Activity, Requests and the admin pages" section, released as v0.3.3) and field notes F25 and item 62, with the reviewer's rulings in `docs/DESIGN-DEVIATIONS.md` (v0.3.3). This completes version 2.

**One card for anything in flight.** A download, an import or a request that is on its way is a **Flight** (the API's one shape), shown by one **FlightCard** wherever it appears: Home's harbour board, the status tray, Activity, Requests, the household's Home and a title's "Where it stands". Its state is decided on the server in one place (`internal/downloads/harbour.go`) and its words are made in one module (`components/v2/flight.ts`); `testdata/flight/cases.json` is read by both the Go and the web tests. The harbour words, with their symbols: ○ Waiting, ◐ At sea (with its share, or "paused"), ◐ Unloading, ▲ Delayed, ● Docked, ✕ Lost (only when nothing will try again). "Downloading", "importing" and "stalled" are never status words. A member's flight leaves out the client, the indexer, the score and the release name.

**Version 2 primitives (v0.3.3), in `web/src/components/v2`.** Each has a story (Storybook: "Version 2/Harbour", "Version 2/Bridge") and tests (`flight.test.ts`, `FlightCard.test.tsx`, `v2.test.tsx`).
- **`FlightCard`** in three sizes: `compact` (the poster, the title, the pill, a progress line and one line of what is happening), `full` (adds the speed, client, indexer and score, and the release's name under it; Activity) and `row` (one line; a title's page).
- **`NeedsYouCard`.** What happened as its heading (symbol and words), the title it is about, why, and the fix in place as buttons, on a warn or error ground.
- **`RequestCard`.** A request waiting for a yes: the poster, who asked and when, their allowance and the profile it would use, in words, then Approve | ▾ (the Add dialog as "Approve with…", which holds the note) and Decline (a small popover with an optional reason). No fields on the card.
- **`InstrumentStrip`, `Instrument` and `Trace`.** The instruments in one hairline panel, titled by a sentence. Only what measures against a limit keeps a dial (library pressure, disk); speed is a still trace with its number; the rest are readings in words.
- **`Page`, `PageHead` and `Section`.** A bridge page's frame: its icon and title, the sentence that says how things stand, and for a settings page how it saves; the page's one brass button on the right.
- **`SettingsGroup`.** A sentence-case heading and a sentence of help in the reading font beside the fields (from 900 px), or above them (`stacked`, for cards and tables). Groups are set apart by a hairline, not boxed.
- **`OnThisPage`** (and `OnThisPageLayout`): a long settings page's groups as links, staying in view beside the page from 1120 px.
- **`HealthRow`.** A health check: a symbol and a word, what was found, and its fix.
- **`TextBox` and `RadioList`** (item 62; story "Version 2/Fields", `Fields.test.tsx`). A labelled text field with its help under it and a problem in words with ✕ (`mono` for an address or a key); and a few choices as a fieldset, each line its whole target, brass when chosen, with the field an "Another…" choice opens under them.
- **Retired in v0.3.3:** `CommandBar` and the stat-tile strip (`StatTiles`). `HeroBackdrop` and `GlassPanel` remain only on Setup, Import and Sign-in.
- **Calmed for everyone:** form labels (`Field`), a switch's on/off word and `DataTable`'s headings are in the reading face, sentence case. No label's text changed.

**The owner's Home.** Something to watch first: the latest arrival with cream Play, else tonight's episode. A sentence for the week ("This week 3 films and 12 episodes docked, 48 GB in all…") with "View as the household" beside it. Then, in this order: **Needs you** (three cards at most, then "N more in Activity"; a held-up import has its fixes in place, a request has Approve | ▾ and Decline), the **Harbour board** (compact FlightCards), **Just docked**, **Tonight and this week** (only the days with something due, the rest in one line), and the instruments, titled by the weather word ("● Fair · 412 of 416 followed titles here"). What used to be on Home and isn't is one click away: the Wanted rail's links and "Search all missing" are under library pressure, requests are in Needs you, and the queue is behind the board.

**The status tray** shows the same Needs you cards and flights, then "See all in Activity", the clock and the next RSS run. A resting indexer heals itself, so it doesn't count in "need you"; a failing one does, and the bridge's note says which ("▲ 1 resting", "✕ 1 failing").

**Activity.** A sentence, then Needs you first, At sea, Waiting (what delay profiles hold and until when, and subtitle syncs), and Lately (the history, sorted by its headings in the address). Cards or Table: the Table keeps the queue's columns, sorted by `?qsort` and `?qdir`.

**Requests.** The owner's: a sentence, Waiting for you (RequestCards), On their way (flights), allowances as small dials, Arrived as a row of posters, and every request in a table. A member's: their own requests as flights with their steps, and Play once one is ready. People (Settings · Users) has the people table and Invite.

**Indexers** is one page: a sentence naming what is failing and why, and what is resting and until when; one table with each row's fix on it (Try now, Replace, Edit, Test); then Search and FlareSolverr, rate limits, feeds for other apps and the Cardigann definitions as groups. Settings · Indexers redirects to `/indexers#search-settings`. Add indexer, the page's one brass button, opens the picker in a sheet. Download clients are on Connections only.

**The Add indexer picker** (field notes item 62). A search box over every bundled site with the list always open under it: focus stays in the box while the arrows move through the sites (`aria-activedescendant`), Enter picks, Escape clears the search and then closes. Public, Semi-private and Private, and Films, TV and Music, are toggles (several mean any of them; none means all). The Popular row comes first and follows the filters; it steps aside while you type. Each site says its type, language, what it has, a line about it and what it needs as a symbol and a short word (▲ Cookie, ▲ Sign-in, ▲ API key, ▲ FlareSolverr; nothing for a site with no account). A picked site says what it needs in a sentence, with FlareSolverr's state checked live in three words (● answering, ✕ not answering, with its fix, or ▲ not set up), and its addresses as one-click choices, with "Another address". A failed Test and save is a NeedsYouCard naming the step (couldn't reach the site, sign-in refused, captcha, the browser check) with its fix, the other addresses to try, "Route through FlareSolverr and test again" where it helps, and "Save it switched off" when the site or its check is out of reach. "Or connect by address" is the Newznab and Torznab form.

**The settings pages** (General, Files and naming, Connections, Notifications, People and a person, Profiles) are SettingsGroups, with On this page on the long ones, and each says at the top how it saves. Each page kept its own way of saving (General and Files and naming have Save settings for the page; connections and channels save from their dialogs; Profiles' editor has Save profile), now stated in words.

**⌘K finds a setting** by its group's heading or its field's label ("port", "hardlinks", "quiet hours") under "On the bridge", and opens that group on its page; members never see these.

**System** opens with the health checks, each with its fix, then running jobs and background work, the file details, the resources as readings, backups, logs and about.

**Coming up.** A sentence with the week's range, then storm warnings above the week, then the days that have something due as columns of poster cards (a phone keeps its agenda), with Series, Films and Music as a filter. No legend and no coloured squares: every card says where it stands.

**The artist page** stands on the title-page skeleton: a hero with Back to Music, the newest album's cover beside the name, where the artist stands as a pill ("4 of 6 albums here · 2 wanted") and four facts at most as chips (the years, the genres, what is here, the next release). Then **Albums**: the discography as square posters with sentence-case badges (● Here, ▲ Wanted, ▲ Upgrade wanted, ◐ At sea 40%, ○ Out 2 Dec, ○ Not followed), the chosen one with a brass line under it; then the chosen album's pill (its flight while it is at sea) and the owner's two searches, its tracks as rows, its Details, and for owners and admins How StayArrwhile handles it (Follow this album, Edition). **Releases** (an album's interactive search, in the film's frame; `?manual=true` opens it searching) and **History** are the owner's tabs, after a hairline; the household gets no tabs. Captions are in the reading face; mono is left for the album's folder. The coverage dial is gone.

## 12. v0.4.1's design passes and primitives
The owner chose the sign-in and quiet-hours designs from sketches (field notes items 98 and 101); 100 and 103 follow the sketches described there.

**New primitives, in `web/src/components/v2`** (stories "Version 2/Layout", "Version 2/Bridge", "Version 2/Title"):
- **`DividedGrid`** (item 99). Cells set apart by hairlines, in place of the `gap-px … bg-line` trick: each cell draws its own top and left hairline and grows to fill its row, so a lone or odd last cell spans it and there is never an empty, divider-coloured cell. `cols` gives the columns from each breakpoint up; `minCell` keeps cells from getting narrower than a width (the old auto-fit grids). A test keeps the old trick out of any grid that wraps.
- **`HashLink`** (item 94). A link to a place on the current page. The served page has `<base href>`, so a bare `href="#id"` resolved to Home; this one's address is the page's own path with the fragment. On this page, the skip link and Requests' "See all" use it.
- **`HealthRow`**, laid out again (item 100): a fixed 170 px status column, then the name and what it found, then the fix. The status is the symbol and word in the tone's colour on top and the measurement under it, small and grey ("● Reachable" over "46 ms"). ○ is grey even on a row that is fine. A row that is fine has no button: its name is the link to the place.
- **`EpisodeRow`**, laid out again, and **`SeasonFacts`** (item 103). The row is the picture (136 px; the still, else the series' backdrop cropped closer, else a tile with the number) | the number and title (two lines at most), "12 Nov · 59 min" and a two-line summary | the status, search and the arrow. What the season's files share is said once above the list ("All 8 episodes: 1080p web · H.264 · DD+ 5.1 · subtitles in 27 languages", Show for the languages); a row says only what differs ("◐ 720p web · differs from the rest of the season").

**Plain quality words** (`web/src/lib/qualityWords.ts`, and `internal/quality/words.go` for the server): "1080p web", "4K Blu-ray", "720p TV". Both read `testdata/quality-words.json`.

**The calm centre** (item 98, concept A): sign-in, signed out, session ended and setup's welcome. Flat ink with nothing behind it; the stacked lockup and the tagline small in Fraunces italic, centred, over a column of about 360 px; one brass button and an outline button per connected media server; the line under it names only the connected servers. The heading is for screen readers ("Sign in"); the lockup is the visible welcome. `HeroBackdrop` and `GlassPanel` are now only on Import and setup's later steps.

**Quiet hours** (item 101, concept A): a flat 24-hour strip from noon to noon, so the night is one unbroken brass band in the middle, with a teal line for now (its time is in the status line). Two native dropdowns in half-hour steps; the exceptions are "Still send at once", each saying "Sends at once" or "Waits until 07:00" in grey.

**Focus from script** (item 89): an element focused by the page rather than by a key (a new step's heading) carries `data-programmatic-focus` and draws no ring; the next Tab stop's ring shows as usual.

## 13. One poster badge vocabulary (v0.4.3)
Field notes item 107. A poster's badge says **where a title stands**, in the same word everywhere. **What just happened to it** (it docked, it was upgraded) is an event, so it is the line under the poster, in the rows that are about time, never the badge. The server makes its badges in one place (`internal/api/badges.go`) and the web in one module (`web/src/features/library/badgeWords.ts`); `testdata/badge-words.json` lists the words, and both sides' tests hold every badge to it.

| Badge | Means |
|---|---|
| ● Here | The library has it |
| ◐ At sea 62% | Downloading, with how far |
| ◐ Unloading | Being imported |
| ◐ Partly here | Some of it is here (an artist's albums) |
| ○ Asked / ◐ Asked | Asked for: waiting for a yes / approved and on its way |
| ▲ Wanted | Followed and missing, or an upgrade is wanted (the line under it says which) |
| ▲ Needs you | Something only a person can settle |
| ○ Out 3 Feb | Not out yet, with its date |
| ○ Not out yet | Not out yet, no date known |
| ○ Not followed | In the library, but not followed |
| ○ Not here | Discover and search only: the library doesn't have it |

**One visibility rule.** In the library's own rows and grids (Films, Series and Music, Home's New in the library, a member's Ready for you, Requests' Arrived) "● Here" is left off: the usual case is quiet, and only what someone would act on or wait for is said. Discover and search mix in titles the library doesn't have, so they say "● Here".

| Surface | Badge | The line under it |
|---|---|---|
| Films, Series: Just docked, Recently upgraded | none (Here is quiet) | "Docked 2 h ago · 1080p web", "Upgraded 13 h ago · 4K Blu-ray remux" |
| Films, Series: At sea and wanted | ◐ At sea 62%, ▲ Wanted, ○ Out 3 Feb | "searched 2 h ago · upgrade wanted", "3 episodes missing" |
| Films, Series, Music: genre rows and the grids | none, or the state if it isn't Here | the year and the facts |
| Music: artists | ◐ Partly here, ▲ Wanted, ○ Not followed | how many albums are here |
| Home: New in the library (the owner's) | none | — |
| Home (a member's): Ready for you, New in the library | none | "Docked 2 h ago · You asked" |
| Home (a member's): Your requests | ○ Asked, ◐ Asked, ◐ At sea 40%, ▲ Wanted, ○ Not out yet | the next step, or why nothing was found |
| Requests: Arrived | none | "Docked 2 days ago · For Sam" |
| Discover, a person, a collection, search | ● Here, ◐ At sea, ○ / ◐ Asked, ▲ Wanted, ○ Out 3 Feb, ○ Not here | the year and rating |
| Films table, filters and search's library rows | Here, At sea, Wanted, Not out yet, Not followed | — |
| A series' seasons (Add with…, the season list) | Here, "3 of 8 here", Asked, Followed, Not here | — |

Home's owner row was "Just docked" but sorted on when a title was added (one brought over from Radarr counted), so it is "New in the library"; "Just docked" is the library pages' row of arrivals, sorted on the import. Flights keep the harbour's words (○ Waiting, ◐ At sea, ◐ Unloading, ▲ Delayed, ● Docked, ✕ Lost): a flight is a journey, so it docks; a poster is a title, so it is here.
