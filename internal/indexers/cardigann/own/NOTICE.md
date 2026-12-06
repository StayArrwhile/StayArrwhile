# StayArrwhile's own Cardigann definitions

The `.yml` files in this folder are written and maintained by StayArrwhile,
for sites that neither Prowlarr/Indexers nor Jackett has a definition for.
They are built into the program, and load beside the 558 Prowlarr/Indexers
definitions that ship as their own files in `indexer-definitions` (see that
folder's NOTICE.md), making 559 in all (RuTracker, below, is hidden until it
has been checked, so it isn't counted). A definition in
`/config/definitions` with the same id replaces one of these.

## ext-to.yml: EXT (https://ext.to/)

Field notes item 63, v0.3.1 (26 Nov 2026).

| | |
|---|---|
| Upstream checked | Prowlarr/Indexers `definitions/` at master `56b20b19c18fee53869fca2bca72ba59101da2f9` (25 Nov 2026), and Jackett `src/Jackett.Common/Definitions` at master `60ca09e570481b9e2d8f09d4e2dc28f6dd14cec9`: neither has an EXT definition. `extratorrent-st` is a different site. |
| Page structure from | The site's own public repository, https://github.com/ext-torrents/ext-torrents.github.io (`index.html`, commit `9c88f5f2045f36cfa3e29d5f6a2683d02a4087af`, April 2019): the results table, its columns (name, size, files, age, seed, leech), the category icons, the `.torrent` link named after the info hash, and the `/search/?q=` form. |
| Live site | Not read. ext.to answers with Cloudflare's browser challenge, which StayArrwhile doesn't try to get past outside FlareSolverr, so the selectors couldn't be checked against today's pages. If the site has changed its markup since 2019, the definition needs adjusting. |
| Needs | FlareSolverr (`flaresolverr: true`, StayArrwhile's own key: the Add indexer panel says so and ticks it). |
| Tests | `TestOwnExtTo` in `internal/indexers/cardigann/exto_test.go`, against synthetic pages in that structure (`testdata/cardigann/fixtures/bundled/ext-to`), with the demo library's titles and made-up hashes. CI never contacts the site. |

Grabs use a magnet made from the info hash, not the `.torrent` link, which
points at a third-party file host.

StayArrwhile's own definitions are under the same licence as StayArrwhile
(GPL-3.0).

## rutracker.yml: RuTracker (https://rutracker.org/)

Public issue #94.

| | |
|---|---|
| Upstream checked | Prowlarr and Jackett support RuTracker in their own code, not with a definition, and neither was used for this one. |
| Page structure from | TorrentPier, the forum software the site runs: the sign-in form (`login.php`: `login_username`, `login_password`, a captcha image and `cap_code_…` when the site doubts a sign-in), the signed-in marker `#logged-in-username`, the tracker search (`tracker.php?nm=…`) and its results table (`table#tor-tbl`, rows `tr.hl-tr`, the topic link `a.tLink`, the forum link `a.gen.f`, the size and date as sort keys in `data-ts_text`, `.seedmed`, `.leechmed`), and the `.torrent` at `dl.php?t=<topic>`. The site's pages are windows-1251. |
| Categories | By the forum's name ("… (lossless)", "… (lossy)", "… сериалы", "… кино") and then the release's own title ("lossless", "kbps"), not by forum ids: those number in the hundreds and change. |
| Live site | **Not read, and not checked with an account.** The search page and the forum list need a signed-in account, and none was used. So the definition is hidden: it is listed only when `STAYARR_PREVIEW_INDEXERS` names it (`rutracker`, or `all`). |
| Politeness | One request every two seconds (`requestDelay: 2`); a 429, or the site's "too many requests" page, rests the indexer. |
| Tests | `TestOwnRuTracker` and `TestOwnRuTrackerCaptchaAsksForTheCookie` in `internal/indexers/cardigann/rutracker_test.go`, against a strict fake serving synthetic pages in that structure, in windows-1251 (`testdata/cardigann/fixtures/bundled/rutracker`), with invented names, topics, users and numbers. CI never contacts the site. |

**What a check needs, before it is listed for everyone** (someone with a free account, in a browser, the definition switched on with `STAYARR_PREVIEW_INDEXERS=rutracker`):

1. **Sign-in:** a username and password sign in (Test on the indexer says so), and a wrong password says so. If the site shows a captcha, the indexer asks for the cookie, and a pasted `bb_session=…` cookie works for searches and grabs.
2. **A results page:** search for a well-known album. Each row's title, size, seeders, leechers, completed count and date match what the site shows, and Grab downloads its `.torrent`. If any is empty or wrong, compare the page's markup with the selectors above.
3. **Categories:** a lossless album reads as Audio/Lossless, an MP3 album as Audio/MP3, a film as Movies and a series as TV, judging by the forum names the site uses today.
4. **Cyrillic:** a search for a Cyrillic artist finds them (the words are sent in windows-1251).
5. **Mirrors:** the second address in `links` works where the first is blocked.

Once checked, a small change takes `rutracker` out of `Unverified` in `preview.go` and this note's "Not read" line.
