# 2 · Your folders

**In short:** StayArrwhile keeps your library in three folders, one each for films, series and music, inside one media folder. It also has to see the folder your download client saves finished downloads to. When downloads and the library are on the same disk or share, each import is an instant hardlink that takes no extra space; otherwise it's a copy. At the end, StayArrwhile can write to your library and imports are fast.

## Steps

1. **Lay out your media folder** with one folder each for films, series and music, for example:
   ```
   Media/
     Movies/
     TV/
     Music/
     Downloads/      (optional: the fast layout, below)
   ```
   Already have a library from Radarr, Sonarr or Lidarr? Keep it where it is: StayArrwhile uses the same folders.
2. **Know the names inside StayArrwhile.** Your media folder is `/media` inside the container, so the three library folders are `/media/Movies`, `/media/TV` and `/media/Music`. These are the **root folders** you'll pick on [page 3](3-first-run.md).
3. **Choose where finished downloads go.** In qBittorrent, that's Options · Downloads · **Default Save Path**:
   - **The fast layout:** a folder on the same share as the library, for example `Media/Downloads`. StayArrwhile sees it as `/media/Downloads`, and each import is a quick move or hardlink on the share.
   - **On this PC's own disk:** also works, but each import is a copy across the network, which takes minutes for a big film. Give that folder to the installer as the downloads folder (`install.cmd -Reconfigure`), so StayArrwhile can see it.
4. **Leave "Keep incomplete torrents in"** wherever you like: StayArrwhile waits for qBittorrent to move a finished torrent to the save path before importing it.
5. After [page 4](4-connect.md), check **The bridge · System**: it says **hardlinks OK** when downloads and the library share a filesystem.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| The setup wizard says a folder isn't writable | The share's user can only read (a guest sign-in, say) | Run `install.cmd -Reconfigure` and give a user name and password that can write to the share |
| Imports copy instead of hardlink, and the disk fills twice | Downloads and the library are on different filesystems | Use the fast layout, or accept the copy; System says which you have |
| "Download folder not found" in Activity | StayArrwhile can't see the folder the download client reported | Open The bridge · Connections: the client's card lists its folders, says which StayArrwhile can't see, and offers the remote path mapping |
| "Permission denied" on a Docker host | User `1000` can't write the library folders | `sudo chown -R 1000:1000` your library folders, or give user `1000` write access another way |

## For experts

- **Remote path mappings** (The bridge · Connections) translate a path as the download client sees it (**Remote path**, on **Client host**) into the path StayArrwhile sees (**Local path**). The client's card suggests the mapping when it knows the mount, so you rarely type one.
- **Paths from your old apps** such as `\\nas\share\Media\Movies` or a mapped drive letter are turned into `/media/Movies` by themselves when the library comes across.
- **Root folders** can be added or changed later in The bridge · Files and naming, with each one's free space.
- **The music inbox:** drop unsorted albums into an `_inbox` folder in your music folder (`Media/Music/_inbox`, seen as `/media/Music/_inbox`). With **The bridge · Files and naming · Music inbox** on, each album is identified by its tags and MusicBrainz and filed into Artist/Album folders named by your music pattern: **Ask me** shows where every file would go and files it when you say, **Automatic** files the sure ones and asks about the rest. Nothing is ever filed over another file, the inbox copy stays until the filing is recorded, a partial album isn't monitored (so nothing downloads the rest), and **Undo** puts an album back for 30 days. Covers and notes stay in the inbox.
- **Docker hosts:** the bundle's compose file mounts the volume `stayarrwhile-media` at `/media`, and an optional `STAYARR_DOWNLOADS_DIR` (in `.env`) at `/downloads`.

## Related

- Before: [1 · Install](1-install.md)
- Next: [3 · First run](3-first-run.md)
- [Before you start](../../README.md#before-you-start): what it runs on
