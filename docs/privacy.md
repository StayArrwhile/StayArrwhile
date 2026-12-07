# Privacy: what StayArrwhile sends, and to whom

StayArrwhile is built to keep your library to yourself. There is **no telemetry**: no analytics, no usage statistics, no crash reports and no "anonymous" pings. The interface loads nothing from outside your server either. Its fonts and icons are built in, so even opening the page tells nobody anything.

StayArrwhile only connects to the services **you** set up. Each one is listed below with what it's used for. If you don't set up a service, StayArrwhile never contacts it.

## The services it can talk to

| Service | When | What it sends |
|---|---|---|
| **TMDB** (`api.themoviedb.org`, `image.tmdb.org`) | Once you add a TMDB key | Title searches and TMDB ids for films and series, collections and people, to fetch details, cast and crew, and artwork. Your key goes with each request. |
| **MusicBrainz** (`musicbrainz.org`) | When you use Music | Artist and album lookups, at no more than one request a second (or your own mirror, if you set one). |
| **Cover Art Archive** (`coverartarchive.org`) | When you use Music | Album ids, to fetch covers. |
| **OpenSubtitles.com** (`api.opensubtitles.com`) | Once you add an account | The file's hash, the title and the languages you want, to find subtitles. |
| **Your indexers** | Once you add them | Searches for the titles you want, sent only to the indexers you added. |
| **FlareSolverr** | If you turn it on | The indexer pages it needs to open on StayArrwhile's behalf. |
| **Your download clients** (qBittorrent, SABnzbd) | Once you add them | The releases to download, and status checks. |
| **Your media servers** (Plex, Jellyfin) | Once you connect them | Library refreshes and lookups on your own server. For Plex, sign-in, watchlists and the "Play" link also go through `plex.tv`. |
| **Notification channels** | Once you add them | The messages you chose to send. |
| **Update check** | Only if you turn it on | One request a day to the releases address *you* give it. It's off, with no address, on a new install, and it never downloads or installs anything. |
| **Off-site backup folder** | If you set one | Backup copies, written to the folder you chose. |
| **VPN guard address check** | Only if you type in an address (Settings · Autopilot · VPN guard) | One request every look (30 s by default) to the address *you* give it, to read the public IP StayArrwhile is seen from; it is compared with the home address you entered, on this box. Off, with no address, on a new install: the guard's other checks (a network interface on this box, the interface your download client is bound to) ask nothing outside. |

That's the whole list. Nothing else is contacted.

## Proven at every release, not only promised

Since v0.4.0 every release is checked by a test of this page (field notes F27). The release image runs on a Docker network that has no way out. Every packet it sends is captured, and every name it looks up is logged.

- **A new install, with nothing set up:** the owner is created, the folders are set, and every scheduled job is run at once, twice over. The test passes only if it sent **nothing at all**: no DNS lookup, no connection, no "anonymous" ping.
- **Every service set up:** TMDB, an indexer, a download client and a media server all point at fake ones, a film is added with a search, and every job runs again. The test passes only if everything it sent went **to those fakes**.

The same release check also confirms that the web app loads nothing from outside your server: no fonts, CDNs or analytics. The results are in each release's security report (`stayarrwhile-<version>-security.md`, beside the Windows bundle and inside it).

## Links that leave StayArrwhile

A title's page has three links out: **Trailer ↗** (YouTube), **TMDB ↗** and **IMDb ↗**. They are plain links that open in a new tab when *you* press them. StayArrwhile itself never contacts YouTube or IMDb, never embeds a player, and loads nothing from them into the page. It only knows which trailer to link to because TMDB lists it.

## Reading your files

To show what a film or episode file is (resolution, HDR, audio, subtitles), StayArrwhile reads the file on your own disk with ffprobe. Nothing about the file is sent anywhere, and the file is never changed.

## Your secrets

- API keys, passwords, tokens and session cookies are **encrypted at rest** with a key that lives only in your config folder (`secret.key`).
- They are **never written to the logs**, and they're redacted from exported settings.
- Backups contain `secret.key`, so that a restore onto a new machine still works. **Keep downloaded backups private.**

## Being a good neighbour

StayArrwhile rate-limits every outside service, MusicBrainz and your indexers included. It backs off when a service says it's busy (HTTP 429), so your accounts aren't put at risk.

## Moving in from the *arr apps

Importing from Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr is **read-only**. StayArrwhile only reads from them and never writes anything back.

## Reporting a problem

If you find a privacy or security issue, please report it privately rather than opening a public issue: use GitHub's private vulnerability reporting ([Report a vulnerability](https://github.com/StayArrwhile/StayArrwhile/security/advisories/new)), or e-mail **stayarrwhile@pm.me**. [SECURITY.md](../.github/SECURITY.md) says what happens next.
