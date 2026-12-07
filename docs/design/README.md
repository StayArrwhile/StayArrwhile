# Design reference

- `reference/D2*.dc.html`: 21 mockup screens in the chosen style (D2 · Barometer Cinematic). The markup and styles are inside `<x-dc>`; data and behaviour are in `renderVals()` in the `text/x-dc` script. They need a `support.js` runtime that isn't included, so read them as source. To see them rendered, run `node tools/design-viewer/serve.mjs` and open `/view/D2<Screen>`.
- `tokens.css`: CSS variables + Tailwind v4 `@theme` mapping.
- `fixtures.md`: the invented data the mockups use. Seed dev and stories with it.

| Screen | File | Built in phase |
|---|---|---|
| Overview (hero, barometer, gauges, rails, viewer mode) | D2Overview | 1 (shell), 9 (complete) |
| Films library (grid/table, filters) | D2Films | 2 |
| Film + manual release search | D2Film | 2 |
| ⌘K search and add | D2Search | 2 |
| Quality profiles + custom formats + score preview | D2Profiles | 2 |
| Activity (queue, pipeline, needs you, history) | D2Activity | 2 |
| Settings · Media management | D2Settings | 2 |
| Setup wizard | D2Setup | 1 (steps 1, 5, 6), 3 (4), 6 (2, 3) |
| Import from *arr | D2Import | 3 |
| Empty library | D2Empty | 1 |
| Settings · General | D2General | 1 |
| Series (Undertow) | D2Series | 4 |
| Forecast + storm warnings | D2Forecast | 4 |
| Indexers | D2Indexers | 5 |
| Requests and users | D2Requests | 6 |
| User detail (Sam) | D2User | 6 |
| Settings · Connections (Jellyfin + Plex, clients) | D2Connections | 2 (clients), 6 (media servers) |
| Settings · Notifications | D2Notifications | 6 |
| Phone (viewer) | D2Phone | 6 |
| Artist (music) | D2Artist | 8 |
| System (health, backups, logs) | D2System | 9 |

Note: the figures in the mockups are illustrative and occasionally disagree between screens (e.g. Sam's request count). The data model and fixtures are the source of truth, not the mockup numbers.
