# Showcase mode: the README's pictures with real posters

`tools\media.ps1 -Showcase` takes the pictures at the top of the README (field notes item 65): stills at 1440 px and on a phone (390 px), at device scale 2, into `docs/brand/readme/showcase/`. The README shows stills only (owner, 28 Nov 2026): the four animated WebP clips (`clip-home`, `clip-decision`, `clip-indexers`, `clip-discover`) are made only when named with `-Only`, and go to the git-ignored `.dev/showcase-clips/`, never into the README's folder. Run it again for each release, look at every picture, then commit the changed ones.

```powershell
powershell -ExecutionPolicy Bypass -File tools\media.ps1 -Showcase
```

It needs a TMDB key in `.dev\tmdb.key` (git-ignored; in a worktree it is read from the main checkout) and about 5 minutes. `-Only home,discover` retakes some pictures; `-Offline` uses only the cache; `tools\showcase\showcase.ps1 -Root . -Demo C:\other` uses another throwaway folder (a run that's stopped part way leaves `C:\stayarr-demo` behind: remove it by hand); `tools\showcase\showcase.ps1 -Root . -Keep` leaves the instance running to look around; `-Profile` also makes the organisation profile's pictures (`-Only none -Profile` makes just those).

## What it shows, and what it never shows

- **Titles:** the well-known films and series in [`titles.json`](titles.json), by TMDB id, with their real posters and backdrops. None of them comes from the owner's library. The files are stand-ins whose audio the fake ffprobe reads as English, so a title whose languages (TMDB's original and spoken) don't include English names a profile that takes any language (`"profile": "Any"` in `titles.json`); otherwise its import would be held for its audio. The seed checks every title for this before it adds any.
- **People and places:** an invented household (Rosa, Felix, Juno), one indexer called "Example indexer", and paths under `/media/...` (a drive letter is mapped to `C:\stayarr-demo`, and everything runs from its root). No LAN address, hostname, user name or owner data is on any screen.
- **Nothing real is touched:** qBittorrent, Plex, OpenSubtitles, ffprobe and alass are the fakes from `stayarrwhile fakes`. The owner's *arr apps, Plex and NAS are never contacted.
- **Only shipped features:** a picture or clip shows what a released version does. Anything still on the roadmap stays on the roadmap.

## How it works

| Piece | Does |
|---|---|
| [`showcase.ps1`](showcase.ps1) | Builds the app into `C:\stayarr-demo`, maps a drive to it, starts the fakes, the proxy and a fresh StayArrwhile on 6464, runs the seed and the shots, then stops everything, unmaps the drive and removes the folder |
| [`proxy.cjs`](proxy.cjs) | On 7801–7805: TMDB's API and images, MusicBrainz and the Cover Art Archive, each cached on disk in `.dev/showcase-cache` (git-ignored); and the "Example indexer", a Torznab feed of made-up releases for the showcase titles |
| [`seed.cjs`](seed.cjs) | Through the app's own API: first-run setup, the indexer and the fake download client, the titles, their files, the household and its requests, then a few grabs so the harbour board has something at sea |
| [`shots.cjs`](shots.cjs) | Playwright in Edge at device scale 2: the stills (2880 px wide), and, when asked for, the clips from back-to-back screenshots (into `.dev/showcase-clips/`) |
| [`scenes.cjs`](scenes.cjs) | What each picture shows. Clips are framed on their subject (a 1000 px window scrolled to it and cropped below the top bar, or 1360 px with the whole bar, as the bar's links overlap Search in between: field notes item 73) and exported 1760 px wide at quality 0.9, about 8 frames a second, so the interface can be read at GitHub's 880 px |
| [`webp.cjs`](webp.cjs) | Encodes stills in the browser and packs the clips' frames into animated WebP, each frame only the part of the screen that changed |
| [`profile/`](profile) | With `-Profile`: the organisation profile's pictures (field notes item 87), into the git-ignored `.dev/profile/out/`. `stage.cjs` first stages the autopilot story on the fakes (the VPN drops and comes back; a download sticks with no seeders under Ask me, so Needs you asks; about 6 minutes, the rule runs on the real clock), `record.cjs` records the smooth clips (Discover, Home, the phone, Autopilot) at half the page's speed, `slides.cjs` takes the slideshow's stills, `encode.cjs` makes each into a framed animated WebP, and `security.cjs` sets the newest release's security report (from the main checkout's `dist\`) as a card. Each also runs alone, against a showcase left running with `-Keep` (`SHOWCASE_BASE`, default `http://127.0.0.1:6464`) |

**The TMDB key** is read by the proxy only. The app under test holds a dummy key, so the real one never reaches its database, logs or screens. The proxy adds the key to its own requests to TMDB and never logs a URL (it logs the path the app asked for). The cache holds TMDB's answers, not the key.

**Being a good neighbour:** the proxy asks TMDB at most 10 times a second, MusicBrainz once a second with a proper User-Agent, and backs off on 429 and 503. After the first run almost everything comes from the cache.

**Discover's rows** (trending, popular, genre and studio rows) are built from the lists in `titles.json`, so the pictures show the same hand-picked titles each time. A series list is named with `Tv` on the end (`trendingTv`, `on_the_airTv`); a series list without one is every showcase series. "Because you have …" and "More like this" (a title's recommendations and similar titles) are the showcase's own titles of that kind, those sharing a genre first. Title pages and cast are TMDB's real answers.

## Rights

Posters and backdrops belong to their studios. They are shown, as in most self-hosted media READMEs, to show what the app does with your own library. The README carries TMDB's credit line: "This product uses the TMDB API but is not endorsed or certified by TMDB."
