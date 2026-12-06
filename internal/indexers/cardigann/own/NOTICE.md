# StayArrwhile's own Cardigann definitions

The `.yml` files in this folder are written and maintained by StayArrwhile,
for sites that neither Prowlarr/Indexers nor Jackett has a definition for.
They are built into the program, and load beside the 558 Prowlarr/Indexers
definitions that ship as their own files in `indexer-definitions` (see that
folder's NOTICE.md), making 559 in all. A definition in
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
