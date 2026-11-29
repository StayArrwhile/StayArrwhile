> [!NOTE]
> **An early test build, just for friends.** Things will occasionally break. When they do, [open an issue](https://github.com/StayArrwhile/StayArrwhile/issues/new/choose): that's exactly what this is for.

## 1 · Download

| You need | File |
|---|---|
| **The app** | **`stayarrwhile-v0.4.2-windows-amd64.zip`**. Everything is inside it. |
| Optional | The other files prove the download is genuine (checksums, signature, security report). See [Check a download](https://github.com/StayArrwhile/StayArrwhile#check-a-download). |

## 2 · Install

**Windows** (Docker Desktop running):
1. Unzip the bundle anywhere.
2. Double-click **`install.cmd`**.
3. Answer three questions: your media folder, the port (6262 is fine) and your time zone.

**Any other Docker host** (Linux, Unraid, a NAS): follow [On any Docker host](https://github.com/StayArrwhile/StayArrwhile#on-any-docker-host) in the README.

> [!TIP]
> **Already installed?** Unzip the new bundle and double-click `install.cmd` again. It upgrades in place, keeps all your settings and library, takes a backup first, and asks nothing.

## 3 · The setup wizard

Open **`http://localhost:6262`** (or your server's address, port 6262). The wizard starts by itself:

| Step | What you do |
|:-:|---|
| **1 · Welcome** | Create your owner account: your username and password. |
| **2 · Media server** | Connect **Plex** or **Jellyfin**, where you'll actually watch things. |
| **3 · Download clients** | Connect **qBittorrent** or **SABnzbd**. |
| **4 · Bring your library** | *Optional.* Import from your existing Radarr and Sonarr. It only reads them and never changes them. |
| **5 · Paths and naming** | Where films, series and music live, and how files are named. |
| **6 · Ready** | You're in. |

Every step after the first can be skipped and finished later in **Settings**. When it asks, add a free **TMDB API key** (from [themoviedb.org](https://www.themoviedb.org/settings/api)): it's what fills in the posters, titles and descriptions.

## 4 · What's fixed

### Downloads and your library
- **Albums you already have are never downloaded again.** A nightly refresh could switch an album to a different edition, so a complete album looked incomplete and got grabbed a second time.
- **Files already on your disk are found.** A film or series folder you added yourself shows up under **Found on disk**, ready to add, instead of showing as "Not here" and being downloaded again.
- **Resting indexers stay resting.** An old answer from an indexer you'd just deleted could wake its replacement early.
- **Quality profiles can be deleted.** If one is in use, you can move its titles to another profile first.
- **The Harbour board tells the truth.** "Docked today" really means the last day, each card says "today" or "yesterday", and an upgrade is shown as an upgrade, not a new arrival.

### Subtitles
- **OpenSubtitles VIP accounts keep working.** Searches were refused with "Invalid domain" after every sign-in.
- **Music files are no longer sent to the subtitle search,** which ended in a database error.

### Notifications
- **A weekly digest with nowhere to go now says so,** instead of quietly "sending" to nobody. Settings offers to send it to your first channel.
- **Quiet hours explain themselves properly.** Storm warnings wait until morning unless you choose otherwise; the old help text said the opposite.

### Screens and layout
- **"On this page" links work.** They, the "Skip to content" link and Requests' "all requests" link used to jump back to Home.
- **On a phone held upright, search results can be added.** Tapping one now opens its preview with **Add**.
- **Episode lists are readable.** Titles get room, details the whole season shares are shown once, and episode pictures show up (they were never being sent).
- **The Films banner stays on the right slide** when you click Next and Previous quickly.
- **No more empty boxes,** such as the one beside a single media server on Connections.
- **Files and naming fits at laptop widths** (1360–1600 px).
- **Search no longer shows internal labels** such as "phase 4".
- **The setup screen's heading doesn't flash a focus outline** as it loads.

### Privacy
- **The installer contains no one's own details.** Example paths and addresses are neutral placeholders.

## Also new in this build
- **Select many titles and change them together:** quality profile, monitoring, subtitles, search, refresh or remove. Every change asks first, in plain words, and simple changes can be undone for a few minutes.
- **Found on disk** (above), with Off / Ask me / Automatic.
- **A calmer look:** the new sign-in page, health checks that line up, quiet hours on a simple day strip, and the new sofa logo.
- **Forgot the owner password?** Run `docker exec -it stayarrwhile stayarrwhile reset-owner` on the machine itself.
