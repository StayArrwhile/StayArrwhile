# F25 · the whole-app UI and flow re-work: design proposal

Design only. No app code changed. Written 26 Nov 2026 for field notes F25 (which takes in F24 and item 56). **Approved by the owner on 26 Nov 2026, all four decisions as recommended. The build has not started.**

**The proposal, rendered:** open `proposal/index.html` in a browser. It holds the mock-ups for desktop and phone, a motion demo you can click, and the reasons.

| File | What it is |
|---|---|
| [research.md](research.md) | Pattern study of Apple TV, Netflix, Disney+ and Seerr: what to borrow, for which screen, and what not to take |
| [audit.md](audit.md) | Every screen of v0.2.5: what's wrong, what's missing, where the flow breaks, with the owner's own points |
| [proposal/](proposal/) | The page's source: `index.html`, `tokens.css` (the proposed version 2 tokens, D2's unchanged plus the new ones), `mock.css` (the proposed primitives as CSS), `page.css`, `mock.js`, `galleon.svg` (a copy of `docs/brand/stayarrwhile-icon.svg`) |
| [plan.md](plan.md) | The build, split into v0.3.0, v0.3.1 and v0.3.2: screens, primitives, server work, risks and pass/fail checks |

## The four decisions, as the owner made them on 26 Nov

1. **Top bar or sidebar.** Approved: a top bar for the places everyone goes, and a side list only on the bridge (the admin side).
2. **How much of D2 stays.** Approved: the palette, brass, galleon, sea words and the dials that measure a limit stay; corners soften, type calms down, dials that only show a count go.
3. **One title page, opened over the row.** Approved: Discover's dialog and the library page become one page per title.
4. **Landing pages.** Approved: every user lands on Home. The owner's is the Overview with Needs you second; the household's is their own (ready for them, their requests, then Discover's rows), built in v0.3.0.

Also settled by the owner on 26 Nov: the admin side is called **The bridge**, and the bar says **Coming up**, not Forecast.

## Reading the proposal's source

- Open `proposal/index.html` through any static file server (it loads its CSS and script by relative path, and three Google Fonts).
- Mock screens are drawn at 1280 px and 390 px and zoomed to fit.
- Posters and backdrops are CSS shapes. Titles, people, studios and addresses are the invented ones from `docs/design/fixtures.md`, plus a few more invented for cast and studios.
- To republish after an edit: publish the six files in `proposal/` to the artifact above.

## One finding that changes the build

The "your copy" panel (F24) assumes each file's resolution, codec, HDR and audio are stored. For films and episodes StayArrwhile imported itself, `media_files.mediainfo_json` is `{}`. v0.3.1 starts with a probe at import and a background backfill. See `plan.md`.
