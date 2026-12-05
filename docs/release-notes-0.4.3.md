# StayArrwhile v0.4.3 (pre-release)

v0.4.3 is **the code audit's release**. A read-only review of v0.4.2 found 116 bugs in 14 areas, each one proved by a test that failed. Every one is fixed here, security and data loss first, along with every item still open from a read-only look at a real install. On top of that, the autopilot does two new things for you.

- **Security fixes:** an admin could make themselves the owner, household accounts could see more than they should, and webhook secrets reached the logs. Details below, in plain words.
- **No more losing data by accident:** a recycle bin set to the library folder emptied the library, and a VPN blip ended the seeding of every imported torrent. These and the other data-loss bugs are fixed.
- **Far fewer unwanted downloads:** the audit found dozens of ways a title could be grabbed again, or grabbed when it shouldn't be. All of them are fixed.
- **Lower the bar (new, F16):** when nothing good turns up for a title for two weeks, it settles for a step lower, then upgrades.
- **Save disk space (new, F18):** as a disk fills up, StayArrwhile prefers smaller releases, then pauses upgrades, so the room left goes to what you don't have yet.
- **Also new:**
  - subtitles only for what you can't understand (item 115);
  - moving titles to another root folder (item 104);
  - music in Found on disk, and "On Plex" on a title's page (item 105);
  - one set of poster badges (item 107);
  - a new weekly digest (item 102);
  - Search's "Ask for it" shows the title first (item 122).

It's still a pre-release, for testing on your own setup, not 1.0. The [v0.4.2](release-notes-0.4.2.md) and earlier notes still apply in full.

## Read this first: what changes on its own

| What | Before | Now (and how to keep the old way) |
|---|---|---|
| The API key | It passed owner-only checks: anything holding it could download full backups and change people's roles | It counts as an admin, never the owner. A script that used it to download backups or change roles is refused: do those signed in as the owner |
| Backups-to-keep and the off-site folder | Any admin could change them | Only the owner. Admins see them read-only |
| Sign-in methods (Settings · General) | "Plex only" still let any Jellyfin user make an account, and "Local account only" still let linked accounts in | The setting is followed for every sign-in. Check it says what you want |
| The calendar feed (`/feeds/calendar.ics`) | Any signed-in account could read it | Only the API key and admins |
| Household accounts (members, kids) | Their pages and live updates carried file paths, release names, indexers, other people's requests, and titles above a kid's limit | Each person gets only what their pages show them |
| Passwords | Only `reset-owner` could change one, though three screens said otherwise | Change yours in Your account; the owner and admins set a new one for a local member who forgot theirs |
| **Lower the bar** (Settings · Autopilot) | A wanted title waited for its profile's qualities for ever | **On (Automatic) by default.** A film, series or album wanted for 14 days, with nothing its profile takes, settles for its profile's fallback: 720p for a 1080p profile, or fewer seeders. It does 20 titles an hour, writes each to Activity, and upgrades when a release the profile wants turns up. To keep the old way, pick **Off** or **Ask me** there. Each profile's fallback is in Settings · Profiles, and each title page has **Back to the profile's own** |
| **Save disk space** (Settings · Autopilot) | Grabs stopped only at the free-space floor | **On (Automatic) by default.** Below 3× the floor (300 GB free with the default 100 GB floor), a folder prefers much smaller releases of the same quality; this also starts early if the storm forecast sees the floor coming within two weeks. Below 2× (200 GB), upgrades pause too, while titles with no file are still grabbed. It's back to normal once there's room. To keep the old way, pick **Off** or **Ask me** there, or set your own thresholds |
| **Left in the download folder** (Settings · Autopilot) | Folders of downloads the client removed by itself stayed for ever | **On (Automatic) by default**, deleting only the folders of downloads already imported into the library. Partial and unknown folders are listed in Activity, never deleted by themselves. A folder another download is using (the same release grabbed again) is never deleted, and nothing is deleted on its own until a folder has been untouched for half an hour |
| The recycle bin | Any folder was accepted, `/media` included, and housekeeping then emptied it | A bin that is, or holds, a root folder (or `/`) is refused, and never emptied |
| A torrent the VPN guard paused | "Remove after import" read it as done seeding and deleted it with its files | Never cleaned up while the guard holds it |
| Removing a download client | Deleted every download it was tracking, so the titles were grabbed again | Refused while it has downloads in flight; switch it off instead |
| The nightly music refresh | 04:00, when MusicBrainz is busiest | A minute between 02:00 and 04:59, chosen once per install; if MusicBrainz is busy, it tries again an hour later, then three |
| A subtitle profile set to "Forced (foreign parts) only" | Kept as it was | Still kept. To use the new **Only what I can't understand**, switch to it in Settings · Profiles · Subtitle profiles. New installs and new Bazarr imports start with it |

## Security fixes, in plain words

Most of these needed an account you had already given someone, and the log leak needed access to the logs. The sign-in lockout bug needed only your sign-in page. Each now has a test that failed before the fix.

- **An admin could become the owner, in two ways.**
  - They could reveal the API key, which owner-only actions accepted, then use it to download full backups or change other admins' roles, even after being demoted.
  - They could unlink their own Plex or Jellyfin account, link it to the owner, then sign in as the owner.
  - Now the API key never counts as the owner, and only the owner links or unlinks accounts on the owner.
- **An admin could delete the owner's backups** by lowering backups-to-keep, **or send full backups to any folder** by changing the off-site folder. Only the owner can change those now.
- **Discord and webhook addresses, which carry a secret token, were written to the logs**, and into the error text when a send failed. Now the logs hide them, and an error names only the site.
- **Many sign-in guesses sent at once got past the lockout.** About thirty passwords could be tried against a lockout meant to stop at ten. Now each guess is counted before it's checked, and a guess past the limit isn't checked at all.
- **Household accounts could see too much.**
  - The live updates sent members and kids every "everyone" event unfiltered: file paths, other people's requests, the owner's notes, and titles above a kid's age limit. Now each person gets only what their own pages would show.
  - An account that was suspended or demoted kept its old rights on a page left open. Now its live updates end.
  - Title pages showed members a download's release name, indexer, client and file names, and artist and album pages showed folders and track paths. Now they show only the state, progress and size.
  - The calendar feed was open to every signed-in account.
- **Sign-in methods weren't followed** for Plex and Jellyfin sign-ins (see the table above).
- **A member allowed to approve requests** could use the owner's "Add with…" choices and any quality profile while approving. Approving now has the same checks as asking.
- **A bad page from an indexer could stop the whole app.** Bytes in a Cardigann site's page that weren't valid text could crash a search. Now that page is read correctly, and a crash in one search is caught there.

## Data loss, fixed

- A recycle bin set to the library folder, or a folder above it, made housekeeping delete the library.
- The Sonarr API's "remove from queue" (used by Overseerr, Recyclarr and scripts) could remove a different download, with its files.
- Importing from Radarr, Sonarr or Lidarr overwrote a StayArrwhile quality profile of the same name that series, artists, requests or the defaults used.
- Saving Paths and naming in setup deleted a root folder that still held series or artists.
- The VPN guard's pause made "Remove after import" delete torrents still seeding (bad for your standing on private trackers).
- A shutdown or restart during an import moved the files but didn't record them, so the library didn't know it had them.
- An import's clean-up could delete a file another import had just staged.
- Cleaning up finished downloads never touches files another download is still using.

## New: Lower the bar (F16)

- **What it does:** when a title you want has had nothing its profile takes for a while (14 days by default), it settles for something a step lower, such as 720p for a 1080p profile, or fewer seeders. It goes on upgrading to the profile's cutoff, so no title waits on "wanted" for ever.
- **Each profile's fallback** is in Settings · Profiles, under the qualities: the qualities it may also take, after how many days, and the seeders while lowered. Until you change it, it's a suggestion worked out from the profile's qualities: the step below its lowest, and a quarter of its seeders.
- **The autopilot decides when** (Settings · Autopilot · Lower the bar):
  - **Automatic** lowers the bar for up to 20 titles an hour, the longest-waiting first, searches for each and writes each to Activity.
  - **Ask me** asks once per profile ("12 titles have waited 14 days for HD-1080p"), with **Lower the bar** or **Keep waiting**.
- **By hand, on every film, series and album page:**
  - Before: "○ Not lowered · after 14 days with nothing, it may take 720p, or 5+ seeders", with **Lower the bar now**.
  - Once lowered: "◐ Bar lowered · takes 720p, or 5+ seeders for now", with **Back to the profile's own**, which keeps that title to its profile for good.
  - A file the fallback brought says "◐ Fallback copy, upgrading".
- **In a manual search,** a release that only the fallback lets in says so, and ranks after any release that passes on its own.

## New: Save disk space (F18)

- **Two steps as a root folder fills up:**
  - Below 3× the free-space floor, it prefers much smaller releases of the same quality.
  - Below 2×, it pauses upgrades too, so the room left goes to titles you don't have yet.
  - At the floor itself, grabs for that folder stop, as before.
- **Early, not late:** when the storm forecast sees the folder reaching the floor within two weeks, the first step starts then.
- **Back to normal** once there's room again, and Activity says so ("400 GB free again").
- **Settings · Autopilot · Save disk space** shows where each root folder stands ("◐ Smaller releases · /media/films · 250 GB free").
  - You can set your own thresholds there.
  - **Pause upgrades now** pauses upgrades everywhere until you turn it off.
  - **Ask me** asks for each folder.

## Also new

- **Subtitles only for what you can't understand (item 115):** a new profile mode. A film in your language gets forced subtitles for its foreign parts. A film in another language gets full subtitles. The choice goes by the file's audio, or by TMDB's original language when the file doesn't say. When a film in your language has no forced track to find, it counts as done, not wanted, so the "still wanted" number shows what's really missing. A sync that shifts a subtitle by more than a minute is flagged for a look.
- **Move titles to another root folder (item 104):** "Root folder…" in select mode, and in Edit film and Edit series. Before you start, it says the size and how long the move may take. The files move first, and the title points at the new folder only once they're there. It stops before a title that would fill the disk, and says so.
- **Music in Found on disk (item 105):** an artist folder no artist owns can be added (matched on MusicBrainz) or matched by hand, and its albums are linked where they are, without moving them. A title page says "● On Plex" (or Jellyfin), linked, next to "◐ On disk, not in the library".
- **One set of poster badges (item 107):** ● Here, ◐ At sea, ▲ Wanted, ○ Out 3 Feb and the rest mean the same on every page. "Docked" and "Upgraded" are the line under a poster, not a badge, and Home's row is "New in the library".
- **The weekly digest (item 102):**
  - It starts with the week's counts. Then it lists what arrived (episodes as ranges), what was upgraded or rescued, what needs you, what's next and what's still wanted.
  - Email has posters, and Discord has embeds.
  - While no channel gets the digest, System and Notifications say so, with **Pick a channel**, and it isn't marked as sent.
- **Search's "Ask for it" (item 122):** a title that isn't in the library opens its details first (poster, year, what it's about), with Ask or Add there.
- **System's Memory gauge (item 123)** shows the memory the app really uses, with the file cache shown apart (it isn't a problem: the system takes it back when it needs the room). System health warns if the container ever ran out of memory.

## Fewer unwanted downloads

**Downloads and searches**
- SABnzbd without StayArrwhile's category put every usenet grab where StayArrwhile couldn't see it, so each one failed and was grabbed again, in a loop. The client's Test now checks the categories.
- A release held by a delay profile was still grabbed after the title was unmonitored.
- A series delay profile held back only the top episode; every other episode was grabbed at once.
- A second release was grabbed over one still downloading even though it wasn't enough of an upgrade, and the import then threw it away.
- A download that imported while a slow search ran was grabbed again.
- A rescued torrent was grabbed again from another indexer.
- Changing a download client's category failed every download in flight and searched again, while the old torrents kept downloading.
- A Blu-ray film was imported as a lower quality (guessed from ".mkv"), and so it was grabbed again.
- Upgrades compared against a file's old custom-format score after you changed a profile or format.

**Requests and moving over from the *arrs**
- Removing and reconnecting Plex asked again for every watchlist title, even declined and watched ones.
- An Overseerr or Jellyseerr request for one season monitored and searched the whole series.
- Carried series and artists whose root folder StayArrwhile couldn't see came in with every file "missing", so the whole library was wanted again.
- Seerr's approved requests searched again for films you had unmonitored in Radarr.

**Music**
- "Taylor's Version" matched the original album.
- Albums whose tracks MusicBrainz renumbered were never complete.
- Switching to another edition unlinked files that were still right.
- Lidarr-named files ("Artist - Album - 01 - Title") were never linked.
- A usenet album import that stopped part way lost track of the tracks it had already placed.
- "Only albums released from now on" monitored the whole back catalogue after a scheduled refresh.

Each of these got albums downloaded again.

**Subtitles**
- One unrelated failure downloaded every remaining candidate, every six hours.
- Two jobs could fetch the same file.

## Other fixes

**Choosing releases**
- TRaSH's "Language: Not Original" format (from Radarr or Recyclarr) rejected every release on its profile, and "Language: Original" never matched.
- Words in an episode's title were read as language or sample tags, so the right episode was turned down for good.
- The series upgrade search always spent its turn on the first series in the alphabet.
- The default "Lossless" music profile turned down every vinyl rip, instead of ranking them lower.
- A film release with no year was taken for any film of the same name. When the library holds two films with that name, it's now refused, unless the indexer's id says which.
- A folder named "Pokémon the Movie 2000 (1999)" lost the "2000" and was matched to the wrong film (item 116).
- A search's summary now gives the reason the right title was turned down, not the first unrelated release's (item 117).

**Downloads and imports**
- qBittorrent's share limit could delete a download before it was imported.
  - Health and the client's Test now warn about it.
  - A download the client dropped offers **Remove and search again**, and no longer blocks other searches for the title.
  - A download that both the client and the disk lost is failed after 30 minutes, and searched again (item 113).
- With qBittorrent 5's "Don't start the download automatically", every grab sat stopped.
- With qBittorrent's "Don't create subfolder", a multi-file torrent could be imported as another download's film.
- Removing a finished SABnzbd download "with its files" left the files.
- A single-file download's import attached other downloads' subtitles and NFOs.
- A season pack import that stopped part way left the episodes it had placed unrecorded.
- An old multi-episode file was left behind when single-episode files replaced it.
- A film removed with its files kept was never offered again in Found on disk.
- The importer turned down a release the indexer had matched by its TMDB, IMDb or TVDB id, because the names differed.
- Upgrading a file with VobSub subtitles left the old .sub behind.
- A disk scan running beside an upgrade could unlink the new file, and two imports for the same film could leave one file orphaned.
- When TMDB renumbers episodes, each file stays on the episode it is.

**Indexers**
- A site's request delay was kept only between the pages of one search. Now it's kept between every request, which matters on private trackers.
- An indexer's error page could be sent to the download client as if it were the release.
- FlareSolverr timeouts weren't recorded.
- Magnet grabs weren't counted toward "grabs an hour".
- The health check's light test could call an indexer well that wasn't.
- A deleted indexer's pause carried over to the next one added.
- An answer that started before a 429 could clear the rest the indexer asked for (item 112).
- While an indexer couldn't be asked, the same searches queued themselves again every few minutes, for ever (item 119).
- System health's Indexers row was green while 4 of 5 indexers rested (item 118).

**Music**
- An import that switched the edition kept both versions in the album folder.
- Albums with no release date were never searched.
- "Import the matches anyway" with no matched track crashed the import.
- A failed cover fetch marked the album "no cover" for good.
- Big release groups lost most of their editions.
- An album credited to two of your artists broke the second artist.
- Albums held in Needs you filled the missing-album search.
- The nightly refresh met a busy MusicBrainz every night (see the table above; item 114).

**Subtitles**
- A download the provider refused, or a changed password, rested the whole provider and blamed the API key.
- Upgrade checks re-searched every recent subtitle on every run, using up the search budget.
- A subtitle still syncing when an upgrade replaced the video was placed for the old release.
- Health counted subtitles for films already removed.
- While the provider rested, manual search said no provider was set up.

**Requests, media servers and notifications**
- Undo on an approved series request deleted the series while it was downloading.
- Removing a person deleted other people's "Me too" votes with their requests.
- An Add from someone whose requests are approved at once now approves the pending request it joins (item 109).
- Seerr requests saved as "Unknown title" never got their titles.
- A failed auto-approve still said "Approved automatically".
- A media-server library with several folders refreshed only one of them, and a library whose folder changed on the server was never updated.
- A dismissed or snoozed storm warning stayed silent, or spoke up when its problem had gone.
- Series import notifications left out the episode list.
- Films and series accepted a music quality profile, and then couldn't grab anything.

**Library, backups and the database**
- A removed title's id was given to the next one added, with its downloads, choices and Play link (migration 00022).
- Series set to prefer season packs starved the missing-episode search.
- Two backups in the same second: pruning deleted the newest and kept the oldest.
- `reset-owner` left the address lock in place, so the new password was refused for up to 15 minutes.
- A request the browser cancelled was logged as an error (item 120).

**The web pages**
- On a phone, the peek sheet still offered Ask after you had asked.
- A film's Releases tab, opened again, showed no table, and Search again didn't search.
- The bulk-remove dialog's "Type N" field vanished every 15 seconds while you typed.
- "Show rejected" off hid good releases.
- Saving an indexer's Edit reset its search timeout.
- "Replace with a direct connection" dropped the indexer's settings.
- Back up now stuck at "Backing up…".
- Continue with Plex never finished on a second try.
- Import review kept showing the sources form during a re-scan.
- Connect Jellyfin said nothing when a field was empty.
- The custom format editor showed a value that wasn't saved.
- Autopilot's Save sent stale settings.
- Dialogs and busy buttons lost keyboard focus.
- Music pages didn't update live.
- General settings' "Saved" time came from your browser's clock.
- The Indexers page's two tables shared one sort.
- "Add a language" held a different language from the one it showed.
- Deleting a custom format that profiles score now asks first and names them.
- A member's quota said "this week" whatever its period.
- The status tray's VPN guard link lost its place.
- Add from disk didn't refresh the title's page.
- Discover's genre pages showed the same titles twice (item 121).

## Upgrading

Double-click `install.cmd` from the new bundle, as before. It backs up first, because the database changes. The migrations run by themselves at start:

- **00022:** the film, series and artist tables are rebuilt, so a removed title's id is never given to the next one. Every row, column and index is kept.
- **00025:** the Plex watchlist record belongs to the person, so reconnecting Plex doesn't ask again for everything.
- **00028, 00029:** an album's MusicBrainz id is unique per artist, and an artist remembers how its albums are to be monitored.
- **00030:** subtitles for what you can't understand.
- **00031:** drops the leftover file records of films removed earlier, so Found on disk offers those files again.
- **00032:** each profile's fallback, and the titles using it.

**Settings to look at:**
- Settings · Autopilot: **Lower the bar**, **Save disk space** and **Left in the download folder** are all on.
- Settings · General · Sign-in methods.
- Any subtitle profile set to forced only.

**Scripts that use the API key** for backups or roles must sign in as the owner instead.

## Checking the download

`SHA256SUMS` lists every file that ships, and `SHA256SUMS.sigstore.json` is its signature:

```
sha256sum -c stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt
cosign verify-blob --key cosign.pub --bundle stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt.sigstore.json --insecure-ignore-tlog=true stayarrwhile-v0.4.3-windows-amd64-SHA256SUMS.txt
```
