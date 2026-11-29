An early test build for friends. Expect the odd rough edge, and please tell me about them in [Issues](https://github.com/StayArrwhile/StayArrwhile/issues).

## What to download

**Just the zip:** `stayarrwhile-v0.4.2-windows-amd64.zip`. Everything you need is inside it.

The other files are optional. They let you check that the download is genuine; the [README](https://github.com/StayArrwhile/StayArrwhile#check-a-download) shows how.

## Getting started

1. **Install it.**
   - **Windows (with Docker Desktop running):** unzip the bundle anywhere, then double-click `install.cmd`. It asks for your media folder, port and time zone, then starts StayArrwhile.
   - **Any other Docker host:** follow "On any Docker host" in the [README](https://github.com/StayArrwhile/StayArrwhile#on-any-docker-host).
2. **Open `http://localhost:6262`,** or your server's address on port 6262. The setup wizard starts by itself:
   1. **Welcome and owner account:** your own username and password.
   2. **Media server:** connect Plex or Jellyfin. That's where you'll watch things.
   3. **Download clients:** qBittorrent or SABnzbd.
   4. **Bring your library:** optional. It reads your existing Radarr and Sonarr and never changes them.
   5. **Paths and naming:** where films, series and music live.
   6. **Ready.**
   
   You can skip any step after the first and finish it later in Settings.
3. **Add a free TMDB API key** when it asks (from themoviedb.org). It's what fills in posters, titles and descriptions.

Already have it installed? Unzip the new bundle and double-click `install.cmd`. It upgrades in place, keeps everything and asks nothing.

## Fixed in this version

- The installer and bundle no longer contain anyone's own network details or folder names. They use neutral examples now.
- The Films banner no longer jumps to the wrong slide when you click Next and Previous quickly.
- An indexer that's resting after errors no longer gets woken early by an old answer from an indexer you'd just deleted.
