# StayArrwhile v0.1.3 (pre-release)

v0.1.3 is the first patch from the owner's real-world testing. It covers items 1, 2 and 4 to 14 in the project's planning notes, and adds F1, a banner on Films and Series. It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.1.0 notes](release-notes-0.1.0.md) still apply in full.

Item 3, a Discover page like Seerr's, is not in this release: the owner deferred it to after v0.1.3. It is now F2 in the field notes.

## Fixed: imports

- **Try again uses the right path (item 13).** StayArrwhile used to stop tracking a download once it was blocked, so Try again kept using the old path after qBittorrent had moved the files.
  - Now it keeps the stored path in step with the client while the download waits.
  - Every import, Try again included, first asks the client where the files are now.
- **Imports wait for qBittorrent's move (item 12).** With "Keep incomplete torrents in" on, a finished torrent sits in the incomplete folder until qBittorrent moves it to the save path.
  - StayArrwhile now waits for that move. Activity says what it is waiting for.
  - It reads qBittorrent's `moving` state and checks whether the torrent's files are still under its incomplete folder.
- **The old file stays until the new copy is in place (item 12).**
  - An upgrade now copies or links the new file next to its destination first.
  - Only then does the old file go to the recycle bin, and the new one takes its place.
  - If that last step fails, the old file is put back, so a title is never missing from the library.
- **Copy progress (item 12).** A copy across the network shows how far it has got, in Activity and on the film's page:
  - "Importing · 45% · 3.5 GB of 7.7 GB · 4 min left"
  - The film page says "Importing" instead of "Downloading · 100%".
- **No hidden files on the NAS (item 12).** Temporary files used to start with a dot, which the owner's NAS hides.
  - An import's copy is now named `<name>.stayarr-<token>.partial`. If an import is interrupted, its copy is removed after an hour without writes.
  - Subtitle work files (`stayarr-sub-…`) and the folder write test lose their leading dot too.
- **"Remove after import" cleans up (item 14).**
  - **When:** a torrent still seeding when it was imported is now looked at again. Once qBittorrent stops seeding it, StayArrwhile removes it with its files. The library keeps its own hardlink or copy.
  - **Files kept:** if the download sits inside a library folder, only the torrent is removed and its files stay.
  - **Nothing removed:** if a file the import placed is missing from the library, the download is left alone.
  - **What it needs:** seeding only stops if qBittorrent has seeding limits: Options · BitTorrent · Seeding Limits, with a ratio or a time, set to stop the torrent.

## Fixed: recycle bin, paths and indexers

- **A recycle bin that works on a NAS (item 11).**
  - **New default:** `/media/_recycle`. The NAS refused `/media/.recycle`.
  - **Checked on save:** saving Media management creates the bin and refuses one that can't work, saying why in plain words.
  - **More choices:** a recycle failure in Needs you now offers Try again, Change the recycle bin, and Replace without keeping the old file. That last one asks first, then deletes the old file for good.
  - **Health:** System · Health says when the bin can't be used.
- **Paths from Windows (item 10).**
  - **Case:** remote path mappings now match Windows paths without regard to case, so `c:\users\you` matches `C:\Users\you`.
  - **Settings · Connections:** each client card lists the folders the client saves to and whether StayArrwhile sees each one. When it knows where a folder is mounted, it offers the mapping with one click.
  - **Installer:** it asks for the download client's folder (optional) and mounts it at `/downloads` from `.env`. Upgrades keep it.
- **The import fills in `/media` paths (item 1).** The installer tells StayArrwhile every name the share has on this PC: its network path and any mapped drive letter, such as `P:`. Radarr's and Sonarr's root folders, such as `\\nas\share\Media\Movies` or `M:\Media\TV`, then map to `/media/...` by themselves.
- **Indexers that read through Prowlarr (item 9).** These are marked "◐ Through Prowlarr: stops working if Prowlarr stops".
  - **Replace with a direct connection:** a button opens the matching definition or the site's own address, filled in except for the key. It removes the Prowlarr copy once the direct one is tested and saved.
  - **Health:** System · Health warns while any remain.

## Fixed: screens

- **Item 4:** Profiles keeps the settings tab bar, at `/settings/profiles` and from the sidebar.
- **Item 5:** Overview's Wanted rail:
  - It counts each kind: "113 missing (78 films · 35 episodes)".
  - Films, Series and Music each open their page already filtered. The filters are now part of the address.
  - "Search all missing" is back.
- **Item 6:**
  - Busy buttons show a spinner, and some say what they are doing ("Adding…").
  - Adding an artist answers at once. The albums arrive while you watch, with "Fetching albums from MusicBrainz… 2 of 4 pages".
- **Item 7:** the download client form has film, series and music categories. Albums no longer go silently into the default.
- **Item 8:** a failed connection test says what failed: "The connection test failed. qBittorrent refused the username or password." When one field is at fault, its message is in the banner and the field is focused.
- **Item 2:** the installer labels each address it lists: home network, VPN adapter, Tailscale. Your home network comes first.

## Added

- **F1, a banner on Films and Series.**
  - **What it shows:** the latest imports over their backdrops, with Play and Details.
  - **How it moves:** it moves on every 7 seconds and holds while you hover or focus it. A Pause button stops it. Arrows, dots and the arrow keys move between slides.
  - **When it stays still:** under reduced motion, or with Animate off.
  - **On a phone:** each slide fills the screen and swipes.

## Upgrading from v0.1.2

- **With the Windows bundle:** run the new bundle's `install.cmd`.
  - **Your downloads folder:** the installer finds the `- C:/Users/.../COMPLETE:/downloads` line you added to `C:\StayArrwhile\docker-compose.yml` and moves it into `.env`. It says so, and keeps the old file as `docker-compose.yml.before-v0.1.3-...`. Any other line it didn't write is shown before it asks to carry on.
  - **The share's names:** it also records the share's names (`STAYARR_MEDIA_NAMES`) from the mapped drives it finds.
- **The database:** v0.1.3 adds migration 00011, for the "Remove after import" clean-up. A "Before v0.1.3" backup is taken first, as on every version change.
- **Read this before upgrading:**
  - With "Remove after import" on, downloads that were already imported are looked at again.
  - Each one still in qBittorrent is removed with its files once qBittorrent stops seeding it. The library keeps its own copy.
  - If you'd rather keep them, turn "Remove after import" off in Settings · Connections before the upgrade.
- **Your settings:** your three remote path mappings and the recycle bin `/media/_recycle` keep working as they are. A mapping typed in a different case now matches too.

## Known limits

- These were tested against fakes that follow qBittorrent's own source, not against the real qBittorrent 5.3:
  - the move-waiting
  - "Remove after import"
  - the folder suggestions
- The installer's upgrade of a hand-edited compose file was tested on this build PC, not on the owner's PC.
- No Discover page yet (F2, deferred by the owner).
