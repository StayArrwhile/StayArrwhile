# 4 · Connect your stack

**In short:** StayArrwhile needs somewhere to find releases (indexers), something to download them (qBittorrent or SABnzbd), and somewhere to watch them (Plex or Jellyfin). Subtitles are optional. Everything is connected from **The bridge**, behind the ship's wheel at the top right, and each connection is tested before it's saved. At the end, all four are connected and **The bridge · System** is green.

## Steps

### A download client

1. Open **The bridge · Connections** and press **Add qBittorrent** (or **Add SABnzbd** for Usenet).
2. Fill in the **Host** and **Port** of qBittorrent's Web UI and its login, from qBittorrent · Options · Web UI. For SABnzbd, its API key is under Config · General.
   - From inside the container, an app on the same PC is reached at the PC's network address, for example `192.0.2.10`, or at `host.docker.internal`. The Windows installer lists your PC's address at the end.
3. Leave the categories as they are (**Film category** `stayarr-films`, **Series category** `stayarr-tv`, **Music category** `stayarr-music`): StayArrwhile tracks only its own downloads, so anything else in qBittorrent is left alone.
4. Press **Test**, then **Save**.
5. Look at the client's card: it lists the folders the client saves to and whether StayArrwhile can see each one. If it offers a **remote path mapping**, add it.

### A media server

1. Still on **The bridge · Connections**, add your media server:
   - **Plex:** press **Sign in with plex.tv**, approve StayArrwhile in the window that opens, then pick your server. There's no token to copy, and your plex.tv password never reaches StayArrwhile.
   - **Jellyfin:** give its address and either an **API key** (Jellyfin · Dashboard · API Keys) or an administrator's **username and password**, used once to get a token.
2. Match each of its libraries to a root folder, so an import refreshes only that folder.

### Indexers

1. Open **The bridge · Indexers** and press **Add indexer**.
2. Type a site's name, or narrow the list with **Public**, **Semi-private** and **Private**, and **Films**, **TV** and **Music**. Each site says what it needs: nothing for a public site, or ▲ API key, ▲ Sign-in, ▲ Cookie or ▲ FlareSolverr.
3. Pick a site, fill in what it asks for, and press **Test and save**. If the test fails, the card says which step failed (reaching the site, the sign-in, a captcha, a browser check) and what to try.
4. Add two or three. More indexers find more releases, and one resting after an error doesn't stop a search.

### Subtitles *(optional)*

1. On **The bridge · Connections**, add **OpenSubtitles.com** with your account and API key (a free account has a daily allowance).
2. Subtitles are then fetched after each import, synced to the audio, and looked for again every 6 hours while they're missing.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| The client's test can't connect | `localhost` means the container itself, not your PC | Use your PC's network address or `host.docker.internal` |
| A download finishes but never imports | The client reports a folder StayArrwhile can't see | Add the remote path mapping the client's card suggests. See [Your folders](2-folders.md) |
| An indexer says it's behind a browser challenge | The site checks for a real browser (Cloudflare) | Run [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr), set its address under The bridge · Indexers, and tick **Route through FlareSolverr** on that indexer |
| An indexer is resting | It answered with errors or asked to slow down | It tries again by itself; the Indexers page says until when, with **Try now** |
| The Plex sign-in window doesn't open | The browser blocked the pop-up | Allow pop-ups for StayArrwhile's address, then press the button again |
| Jellyfin says nothing when you save | The username or password box is empty | Each empty box says what it needs; fill both, or use an API key |

## For experts

- **Prowlarr's indexers** come across with **Bring your library**, still routed through Prowlarr; each has **Replace with a direct connection**, which keeps its tags, priority, limits and categories.
- **Your own Cardigann definitions** go in `/config/definitions`; The bridge · Indexers · Indexer settings · **Reload definitions** picks them up.
- **Other apps can use StayArrwhile's indexers** as Torznab and Newznab feeds. See [Plays well with others](../../README.md#plays-well-with-others).
- **The VPN guard** (The bridge · Autopilot) can pause torrents when your VPN drops: Off, Warn only or Automatic.
- **qBittorrent's seeding limits** decide when a finished torrent stops; once it stops, StayArrwhile removes it and its files, and the library keeps its own copy.

## Related

- Before: [3 · First run](3-first-run.md)
- Next: [5 · Your first title](5-first-title.md)
- [If it doesn't work](../../README.md#if-it-doesnt-work): more symptoms and fixes
