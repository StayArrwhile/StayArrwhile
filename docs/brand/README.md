# StayArrwhile brand

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="stayarrwhile-lockup-stacked-tagline.png">
    <source media="(prefers-color-scheme: light)" srcset="stayarrwhile-lockup-stacked-tagline-light.png">
    <img src="stayarrwhile-lockup-stacked-tagline.png" width="320" alt="StayArrwhile. Drop anchor. Stay a while.">
  </picture>
</p>

**The anchored sofa (F28, 28 Nov 2026).** A line-drawn sofa floats on a teal wave, set close above the name. The name is lowercase `stayarrwhile` in Fraunces, with "arr" in brass italic for the pirates and the i of "while" drawn as a brass anchor. The tagline is *Drop anchor. Stay a while.* It replaces the Popcorn Galleon (v0.2.0 to v0.4.0).

## Files

The SVG files are the masters. Every letter in them is an outline, so they render the same without the font. `masters.cjs` draws them: the sofa, the anchor-i, the spacing of the name and the lockups are numbers in that file, tuned by eye. Change the numbers, never the SVG files, then run:

```
node docs/brand/masters.cjs      # the SVG masters, and the app's copy (web/src/components/primitives/brand.gen.ts)
cd web && npx prettier --write src/components/primitives/brand.gen.ts && cd ..
node docs/brand/render.cjs       # every PNG (name files to render only those)
go run ./tools/icons             # copies the icons into web/public (a test fails while they differ)
node docs/brand/readme/render.cjs   # the README's hero, dark and light
```

`masters.cjs` needs `web/node_modules` (`npm ci` in `web/`). It reads Fraunces from `@fontsource-variable/fraunces` with `fontkit`. The render scripts need Microsoft Edge.

| File | Use |
|---|---|
| `stayarrwhile-mark.svg` / `-light.svg` (and `.png`) | The sofa on its wave, on its own: cream lines on dark, ink lines on light. |
| `stayarrwhile-wordmark.svg` / `-light.svg` | The name on its own. |
| `stayarrwhile-lockup-stacked-tagline.svg` / `-light.svg` (and `.png`) | **The main lockup:** the sofa, the name close below it, then the tagline. Used on sign-in, the setup wizard's welcome and the README. |
| `stayarrwhile-lockup-stacked.svg` / `-light.svg` (and `.png`) | The same, without the tagline. |
| `stayarrwhile-lockup-side.svg` / `-light.svg` (and `.png`) | The sofa left, the name right. Used in the app's header (drawn there by `Logo` and `Wordmark`). |
| `stayarrwhile-lockup-side-tagline.svg` / `-light.svg` (and `.png`) | The same with the tagline under the name, for banners. |
| `stayarrwhile-anchor-i.svg` | The anchor-i beside Fraunces' own i, on the baseline and x-height. A reference sheet, not for use. |
| `stayarrwhile-icon.svg`, `stayarrwhile-icon-{512,192,180}.png` | The app icon: the sofa on its wave on an ink tile. Used for the PWA (192, 512) and the Apple touch icon (180). |
| `stayarrwhile-icon-64.svg` / `.png` | The 64 px cut: no feet, heavier lines. |
| `stayarrwhile-icon-32.svg` / `.png` | The 32 px cut, drawn on its pixel grid: the back an arch, bold arm posts, a three-hump wave. The PNG favicon. |
| `stayarrwhile-icon-16.svg` / `.png` | The 16 px cut: a filled silhouette (back, arm bumps, seat, feet), no wave. It is also the SVG favicon, since a browser tab draws it at 16 px. |
| `stayarrwhile-icon-maskable.svg` / `-maskable-512.png` | The PWA's maskable icon: full bleed, the drawing inside the 80% safe zone. |
| `stayarrwhile-social.png` | The 1280 × 640 social preview: upload it in GitHub · Settings · Social preview. |
| `readme/hero.png` / `readme/hero-light.png` | The README's hero: the stacked lockup on a flat ink (or cream) panel, nothing else. The README shows the light one in GitHub's light theme. The source is `readme/hero.html`. It is the README's only drawn picture: the feature tiles, the six gauges and the voyage became plain text (owner, 28 Nov 2026). |
| `readme/showcase/*.webp` | The README's screenshots (A look around), from `tools\media.ps1 -Showcase`. The animated clips are no longer in the README; the tool makes them only on request, outside the repo. |
| `release/<version>/` | Each release's before-and-after pictures. |

## Colours

Four colours, on dark and on light. In the app they are tokens. The brand SVG files use hex.

| | Dark | Light | App token |
|---|---|---|---|
| Ink (background) | `#0b100f` | `#f3eee2` | `--bg` |
| Lines and letters | cream `#ece7da` | ink `#1d2522` | `--text` |
| Brass ("arr", the anchor-i) | `#e8b04b` | `#8f6114` | `--brass-house` |
| Sea | `#6fd6c8` | `#1f8f82` | `--teal` |
| Tagline | `#b8b2a4` | `#5f5a4e` | `--text-2` |

The light brass is darker than the sketches' `#a8741a`, which measured 3.5:1 on cream. `#8f6114` measures 4.6:1 on `#f3eee2` and 5.4:1 on white, so the anchor-i holds up at text sizes. Red is not a brand colour. In the app it only means something, such as ✕ failed.

## The wordmark

- **Letters:** Fraunces 400 at optical size 48, with WONK 0 so the h stands upright.
- **"arr":** italic 500 at 1.15× the size, brass.
- **The anchor-i** is drawn to Fraunces' own i:
  - the ring sits where the dot sits;
  - a thin neck keeps the dot's gap;
  - the stock is the serif at x-height;
  - the shank has the stem's weight;
  - the arms, with their flukes, are the foot.

  At reading sizes it reads as "while".
- **Spacing:** fixed in `masters.cjs`.
- **The tagline:** Fraunces italic 400, at 0.38× the name's size.

## The app

- **The primitives** (`web/src/components/primitives/Wordmark.tsx`):
  - `Logo` draws the sofa; its lines thicken as it shrinks.
  - `Wordmark` draws the name from `brand.gen.ts`. It is one image named "StayArrwhile", so a screen reader never spells out its letters.
  - `BrandLockup` and `Tagline` stack them.
- **Where each appears:**
  - the header: the sofa beside the name;
  - sign-in: the stacked lockup above the form;
  - setup: the side-by-side lockup in its bar, and the stacked lockup as the welcome heading;
  - System · About: the sofa beside the heading.
- **Fraunces** is self-hosted (`@fontsource-variable/fraunces`, italic only, for the tagline). Nothing is loaded from outside. Its token is `--font-brand`.
- **Icons:** the favicon and PWA icons are copies of the files here (`go run ./tools/icons`).

## Rules

- **Size:**
  - Keep the stacked lockup's name at least 28 px, so the tagline stays 11 px or larger.
  - Below 64 px, use the hand-cut icons rather than shrinking the full drawing.
- **Space:** keep clear space around a lockup of at least the name's x-height.
- **Behind the brass:** never set the lockup on the brass sun or a busy photo. The app hides its sun where the two would meet.
- **Don't:**
  - recolour "arr" or the anchor-i;
  - set the name in capitals;
  - add a sail, popcorn or a flag;
  - stretch the drawing.

## Credits

- **Fraunces** by Undercase Type (Phaedra Charles and Flavia Zimbardi), © 2020 The Fraunces Project Authors. It is licensed under the SIL Open Font License 1.1; see [Fraunces-OFL.txt](Fraunces-OFL.txt). The masters use its outlines, and the app serves its woff2 files itself.
- **Other fonts:** the app's Archivo, Instrument Sans and IBM Plex Mono are also under the SIL Open Font License, served from the app's own fontsource packages.
