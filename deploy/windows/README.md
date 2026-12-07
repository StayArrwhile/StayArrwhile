# StayArrwhile on a Windows PC with Docker Desktop

There are three steps: pack the bundle on the build PC, copy it over, then double-click to install. The same steps upgrade an existing install later.

## 1. On the build PC: make the bundle

From the repository folder, in PowerShell:

```powershell
powershell -ExecutionPolicy Bypass -File deploy\windows\build-bundle.ps1
```

This packs the newest release (for example `v0.4.5`) into `dist\stayarrwhile-v0.4.5-windows-amd64.zip`, about 65 MB. It uses the image `stayarrwhile:v0.4.5` if it's already built. If not, it builds it, but only from a checkout that is exactly on that tag. Nothing is uploaded anywhere.

Once the images are published on Docker Hub and ghcr.io, a release passes `-ImageRef` with the published image's exact digest, and two zips are made:

- `stayarrwhile-vX.Y.Z-windows-amd64.zip`, a few hundred KB: the installer without the image. `install.cmd` downloads the image from Docker Hub, or from ghcr.io if Docker Hub doesn't answer, by that exact digest, never by a tag, so Docker checks every byte against it.
- `stayarrwhile-vX.Y.Z-windows-amd64-offline.zip`, about 65 MB: the same with the image file, for a PC that can't download it. Its checksum is checked as before, and nothing is downloaded.

## 2. Copy the zip to the other PC

Use whatever is easiest: a USB stick, a shared folder or OneDrive. Unzip it anywhere, for example `Downloads\stayarrwhile-v0.4.5-windows-amd64`.

## 3. On the other PC: double-click `install.cmd`

Docker Desktop must be running in Linux containers mode, which is the default. The installer:

1. **Checks Docker:** confirms it's running, in Linux containers mode, and on the right CPU type.
2. **Gets the image:** with the image file beside it (the offline zip), checks its checksum, then loads it. Without it, downloads the image by its exact digest from Docker Hub, then ghcr.io; if neither works, it says why (no internet, a proxy, a rate limit) and points to the offline zip.
3. **Asks a few questions:**
   - the media folder on your NAS that holds Movies, TV and Music, as a network path such as `//nas/share/Media` (on `-Reconfigure`, the one you gave before)
   - the port, 6262 by default
   - the time zone, Europe/London by default
   - the folder your download client saves finished downloads to, if that is on this PC rather than on the share (optional; see "Where should qBittorrent save?")
   - the share's user name and password, the same ones File Explorer uses
4. **Mounts the share:** it creates a Docker volume for the share, then checks it can be read by listing the top folder, read-only.
5. **Writes the settings:** `C:\StayArrwhile\.env` and `docker-compose.yml`. The share password isn't saved in any file; only the Docker volume holds it. Everything you chose is in `.env`. `docker-compose.yml` is replaced on every upgrade, so don't edit it.
6. **Starts StayArrwhile:** it waits until StayArrwhile reports healthy, then opens `http://localhost:6262`. It lists the addresses StayArrwhile answers on, home network first, and says what each one is. A VPN or Tailscale adapter answers too, always behind the sign-in.

A new install opens first-run setup. Inside StayArrwhile your share is `/media`, so the root folders are:

- `/media/Movies`
- `/media/TV`
- `/media/Music`

### Where things live

| What | Where |
|---|---|
| Settings for the installer | `C:\StayArrwhile\.env` |
| Database, secret key, logs | the Docker volume `stayarrwhile-config` |
| Backups (daily at 03:00, plus before each upgrade) | `C:\StayArrwhile\backups` |
| Your library | the share, through the Docker volume `stayarrwhile-media` |
| Finished downloads, if qBittorrent saves on this PC | the folder you gave, at `/downloads` (`STAYARR_DOWNLOADS_DIR` in `.env`) |

## Upgrading

Make a new bundle on the build PC, copy it over, and double-click its `install.cmd`. The installer sees the existing install, so it asks nothing, gets the new image (from the zip, or downloaded by the new release's digest) and restarts StayArrwhile. Your settings and library stay as they are. If the new version changes the database, StayArrwhile takes a "Before update" backup first.

When you upgrade from v0.1.2 or earlier:
- The installer looks for a `/downloads` line you added by hand to `C:\StayArrwhile\docker-compose.yml`, for example `- C:/Users/you/Downloads/TORRENTS/COMPLETE:/downloads`. It moves that line into `.env`, so this and later upgrades keep it.
- It also shows any other line it didn't write, before asking whether to carry on. A copy of the old file keeps those lines.

To change the share, its password, the port, the time zone, the downloads folder or the memory limit, run `install.cmd -Reconfigure`. The memory limit is 512 MB, which is plenty: StayArrwhile uses about 100 MB, and System shows that use apart from the file cache Linux fills the rest with. An upgrade keeps the one you set, as it keeps the others (they live in `.env`).

## Connecting the rest of your stack

From inside the container, the apps on this PC are reached at its LAN address (the installer lists it at the end, for example `http://192.0.2.10:7878`), or at `http://host.docker.internal:<port>`.

- **Plex:** this PC's LAN address and port 32400, for example `http://192.0.2.10:32400`.
- **qBittorrent:** use the address its Web UI listens on, for example `192.0.2.10:8080`. Then look at its card in Settings · Connections:
  - It lists the folders qBittorrent saves to, and whether StayArrwhile sees each one.
  - For a folder whose mount StayArrwhile knows (`/downloads`, or the share at `/media`), it offers the remote path mapping to add with one click.
- **Moving over from Radarr, Sonarr, Prowlarr and Seerr:** use Import in first-run setup, or later from Settings. It's read-only against the old apps. Root folders on the share, such as `\\nas\share\Media\Movies` or `M:\Media\Movies` (a drive letter mapped to `\\nas\share`), are filled in as `/media/Movies` by themselves. See `RELEASE-NOTES.md`.

### Where should qBittorrent save?

**The fastest layout** has qBittorrent's finished downloads on the same share as the library. Then each import is a quick move on the NAS.

**Downloads on this PC's own disk** (`C:\...`) have to be copied across the network instead:
- On a home network that can be as slow as 15 MB/s, so an 8 GB film takes about 9 minutes.
- StayArrwhile shows the copy's progress in Activity and on the film's page.
- It keeps the old file in the library until the new copy is complete.

**To set up the fast layout**, in qBittorrent · Options · Downloads:
- **Default Save Path:** set it to a folder on the share, for example `M:\Media\Downloads`. StayArrwhile sees that folder as `/media/Downloads`.
- **Keep incomplete torrents in:** you can leave this on this PC's disk. StayArrwhile waits for qBittorrent to move each finished torrent to the save path before importing it.
- **The remote path mapping:** add the one Settings · Connections suggests.

System · Health says whether imports can hardlink or will copy.

## Pausing the old *arr apps while you test

The `arr-pause` folder lets you test StayArrwhile on its own without uninstalling anything:

| Double-click | What it does |
|---|---|
| `status-arr.cmd` | Shows which of Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr are on this PC, how each is installed, and whether it's running. |
| `pause-arr.cmd` | Stops them all, and keeps them from starting again at boot. It asks for administrator rights. |
| `resume-arr.cmd` | Puts every app back exactly as it was, including how it starts at boot, and starts the ones that were running. |

It finds each app however it's installed:
- **A Windows service:** it's stopped, and its startup is set to Manual until you resume.
- **A Docker container:** it's stopped, and its restart policy is set to "no" until you resume.
- **A tray program:** it's shut down cleanly through its own API, using the key in its `config.xml`.

It only stops and starts the apps. Their settings, databases and your media aren't touched, and qBittorrent and Plex keep running. What it paused is remembered in `C:\ProgramData\StayArrwhile\arr-paused.json` until you resume.

While the old apps are paused, StayArrwhile's import can't read from them. Do the import first, then pause.

## Filling the music library with popular albums

`music-lists\add-popular-music.cmd` adds albums from a chart or a curated list:
- **The default:** the 50 most-played albums of all time on [ListenBrainz](https://listenbrainz.org), MusicBrainz's sister project. It needs no account.
- **Other charts:** `-Range year` (or `week`, `month`, `quarter`, `half_yearly`), and `-Count` up to 500.
- **A MusicBrainz series:** `-Source Series` uses *Rolling Stone: 500 Greatest Albums of All Time* (2020) by default. Use `-SeriesId <mbid>` for any other series.

What it does:
- **Shows the whole list first,** marking what it would do with each album, and changes nothing until you type **y**. `-DryRun` only shows the list.
- **Adds each artist with nothing else monitored:** no back catalogue, no future releases. It then monitors just the listed album and searches for it (`-NoSearch` to skip the search).
- **Leaves alone** albums that are already on disk or already wanted, so running it again is safe.
- **Needs StayArrwhile's API key,** from Settings · General. It asks for the key without showing it, or reads `STAYARR_API_KEY`.
- **Runs on this PC by default** (`http://localhost:6262`). From elsewhere, add `-StayArrwhile http://<its address>:6262`, for example `-StayArrwhile http://192.0.2.10:6262`.

**MusicBrainz is slow on purpose:** it allows one request a second and says "busy" under load. A big list can take a while, because each artist's albums have to arrive from MusicBrainz first. If an album shows **LATER**, run the script again later and it picks up where it left off.

## Everyday commands

Run these in PowerShell, in `C:\StayArrwhile`:

```powershell
docker compose -p stayarrwhile --env-file .env logs -f     # follow the log
docker compose -p stayarrwhile --env-file .env restart     # restart
docker compose -p stayarrwhile --env-file .env down        # stop (keeps everything)
docker compose -p stayarrwhile --env-file .env up -d       # start again
```

**Forgot the owner password?** Give the owner a new one from this PC (v0.4.1). It prints the password once; sign in with it and choose your own in Account:

```powershell
docker exec -it stayarrwhile stayarrwhile reset-owner
```

StayArrwhile starts again by itself after a reboot, as long as Docker Desktop starts when you sign in (Docker Desktop · Settings · General).

## Guest or a user account

Many NAS shares accept a guest sign-in for reading. StayArrwhile also needs to **write** to the share, to rename imports into Movies, TV and Music. If guests can only read, first-run setup's Paths step says the folders aren't writable. In that case run `install.cmd -Reconfigure` and enter a user name and password that can write to the share.

## If something goes wrong

- **"Download folder not found" in Activity:** StayArrwhile can't see the folder qBittorrent reported.
  - Open Settings · Connections. qBittorrent's card says which folders StayArrwhile can't see, and offers the mapping.
  - A folder on this PC has to be mounted first. Run `install.cmd -Reconfigure` and give that folder as the downloads folder.

- **"Docker could not open the share":**
  - Check the user name and password, and try them in File Explorer.
  - Check the PC can reach the NAS (open the share in File Explorer).
  - For an older NAS, run `install.cmd -Reconfigure -SmbVersion 2.1`.
- **Other devices can't open the page:** allow Docker Desktop through Windows Firewall on private networks, or open TCP port 6262.
- **StayArrwhile isn't healthy:** the installer prints the last log lines. Docker Desktop · Containers · stayarrwhile shows the rest.
