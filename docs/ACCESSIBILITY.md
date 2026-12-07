# Accessibility

StayArrwhile should work for everyone who runs it and everyone they share it with: by mouse, keyboard or touch, with a screen reader, with reduced motion, and on a phone. Accessibility is part of the definition of done for every screen, not something added later.

## What we aim for

The [Web Content Accessibility Guidelines (WCAG) 2.2](https://www.w3.org/TR/WCAG22/), level AA, across the whole web app.

## How it's built and checked

- **Contrast:** all text is at least 4.5:1, including small labels and text over artwork (which only ever sits on a darkened scrim). A test checks every colour pair against the worst case.
- **Never colour alone:** every status has a symbol and a word as well as a colour (● ◐ ○ ▲ ✕).
- **Real controls:** real buttons, links, inputs and labels; icon-only buttons have names; the current page is marked for assistive technology; one main heading per page, with real headings for each section.
- **Keyboard:** everything works with the keyboard alone, with a visible focus ring. A "Skip to content" link comes first. In long rows of posters, the arrow keys move along a row and Tab moves between rows, so a big library isn't hundreds of tab stops. Escape and Back close sheets, and focus returns to where you were.
- **Touch:** targets are at least 44 × 44 px on a phone and 40 px elsewhere, with room between them. Pages never scroll sideways at 360 px.
- **Motion:** every animation stops under your system's "reduce motion" setting; Settings · General · "Animate dials and rails" also turns off the dials' and rails' movement.
- **Live updates:** progress and results that change on their own are announced politely to screen readers.
- **Checked on every change:** the browser tests run [axe-core](https://github.com/dequelabs/axe-core) on every page, as an owner and as a household member, at desktop and phone widths; each design component has an accessibility check in its gallery; and CI must pass before anything is merged.

## Supported environments

The current versions of Chrome, Edge, Firefox and Safari on desktop, and Safari on iOS and Chrome on Android, with your system's own screen reader and zoom. The automated browser tests run in Chromium; the others are checked by hand.

## Known limitations

- **Automated checks catch most problems, not all.** Testing with screen readers (NVDA, VoiceOver, TalkBack) is done by hand and isn't yet routine for every release.
- **One dark interface.** There's no light theme or high-contrast theme yet.
- **English only** for now; other languages are on the [roadmap](../ROADMAP.md).
- **Artwork** (posters, backdrops, album covers) comes from TMDB and the Cover Art Archive. It's labelled with the title it shows, not described.
- **Pictures and clips in the README** have text alternatives, but the clips show the app moving and have no audio description.

## Report a barrier

If something gets in your way, it's a bug: please [open an issue](../../../issues/new/choose) with the Bug report form and say what you were trying to do, what you use (browser, screen reader, zoom, keyboard only) and what happened. If you'd rather not post publicly, e-mail **stayarrwhile@pm.me**. Barriers are fixed with the same priority as other bugs that stop someone using the app.
