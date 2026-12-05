# StayArrwhile v0.4.1 (pre-release)

v0.4.1 is **what v0.4.0 showed** after the owner's first days on it: the fixes from real use, two library tools, design passes for four screens, and the new look.

- **Select many and change them together (F29):** pick titles in Films, Series and Music and change their quality profile, monitoring or subtitle profile, search for them, refresh them or remove them. Every change asks first, in words.
- **Found on disk (item 97):** folders and loose files in your root folders that no title owns are found, with a suggested match, to add, match or ignore.
- **Fixes**, first among them **item 93**: two complete albums were downloaded again, and it would have kept happening after every daily refresh.
- **Design passes:** sign-in, System's health checks, quiet hours and the episode list. **The new look (F28):** the anchored sofa.

It is still a pre-release for testing on your own setup, not 1.0. The [v0.4.0](release-notes-0.4.0.md) and earlier notes still apply in full.

## Read this first: what changes on its own

| What | Before | Now (and how to keep the old way) |
|---|---|---|
| An album whose files fit another edition than MusicBrainz's favourite (a 15-track album with more 17-track editions) | Each daily refresh switched it back to the favourite. The tracks it lacks read as missing, and the next missing search downloaded the whole album again | It keeps the edition its files complete. Only you change a complete album's edition (its edition list), and a pinned edition's missing tracks stay wanted |
| Your root folders | Only the folders of titles StayArrwhile had were looked at | The disk scan also lists each root folder, **reading only**, and keeps what no title owns under **Found on disk** (Ask me). It adds nothing by itself. **Off** under Files and naming stops it looking; **Automatic** adds the sure matches, never moving a file |
| A weekly digest routed to no channel | It "went" every Sunday, to nowhere, and said nothing | It isn't sent or counted as sent, and System says "Weekly digest · ▲ Not sent" until a channel gets it |
| OpenSubtitles with a VIP account | Every search after a sign-in was refused ("Invalid domain") | Searches carry the sign-in, and a refusal signs in again once before anything rests |

## New: select many and change them together (F29)

- **What can change together:** the quality profile, monitored on or off, the subtitle profile, search now, refresh, and remove from StayArrwhile (keeping the files, or with them to the recycle bin).
- **Every change asks first.** The dialog says what will happen, in words, before anything changes: "Move 181 films from Any (Films) to HD-1080p?", what follows and how fast, the first few titles and "and 176 more", what's skipped and why ("3 are already on HD-1080p"), and any cost (searches, downloads, files deleted). A profile change names the new cutoff in plain words ("films below its cutoff (1080p Blu-ray) go first"). The button names the action ("Move 181 films"); Cancel has the focus. Removing files says their size and asks you to type the count.
- **Undo for a few minutes** after a change of profile, monitoring or subtitle profile.
- **History and Activity say what happened:** a History line on each title, and one line in Activity ("Moved 181 films to HD-1080p").
- **No search storm:** after a profile change, films below the new cutoff go first in the upgrade search, at its usual pace.
- **Move titles… on a profile** (Settings · Profiles) moves every film or series on it in one go. It is also how a profile in use is deleted (item 95).

## New: Found on disk (item 97)

- **What it finds:** a folder, or a video file loose in a root folder, that no title and no known file owns. It leaves out the NAS's and the system's own folders, the recycle bin and samples. Each gets the title and year read from its name, and a suggested match from TMDB with how sure it is.
- **What you can do:** **Add** it as the suggestion, **Match to…** another title, or **Ignore** it. Adding links the files where they are. A loose file goes into a folder of its own, named by your naming rules, only if you switch that on: it's the only thing on disk Found on disk ever changes.
- **Series:** a series folder's episode files are matched by their names, and only those episodes are monitored, so nothing missing is searched for until you say.
- **Where it shows:** its own page (Needs you's card and ⌘K open it, with **Look now**), and a title's page: a film whose file is on disk says "◐ On disk, not in the library" and offers **Add from disk** in place of Add, so it isn't downloaded again.
- **The Radarr and Sonarr APIs** report the real unmapped folders.
- **Not yet:** adding music found on disk (it is listed), and "On Plex" on a title's page (field notes item 105).

## Fixes

- **Item 93: a complete album is never downloaded again because a refresh switched its edition.** Each import switched the album to the edition its files fit, without pinning it, and the daily refresh switched it back to the edition MusicBrainz lists most. Now an album with files keeps the edition they complete, a release of the same quality is "cutoff already met", and the missing search puts an album back on the edition its files complete without searching.
- **Item 90: OpenSubtitles VIP accounts keep searching.** A VIP account's own host refuses calls without the sign-in token, and searches were sent without it. Now they carry it. A refusal there signs in again once, then falls back to the usual address. After an hour's rest the provider signs in afresh, and while every provider rests, the scheduled run searches nothing and says why.
- **Item 91: subtitle searches skip music files.** Album imports handed their track files to the subtitle search, which ended "episode for file N: sql: no rows". Now only films and episodes are searched, and anything else is one plain line.
- **Item 95: quality profiles can be deleted.** A profile in use is refused with what holds it ("1 series uses this profile, and Sam may request with it"), and **Move them to…** moves it all first: titles, open requests, the people allowed it, and the defaults.
- **Item 102: a weekly digest routed nowhere says so** (above), and the digest settings offer **Send it to Discord** (the first channel set up). It asks first; it never routes the digest by itself. The digest's new content comes with F19 (v0.4.3).
- **Tooling (items 77, 80, 85 and 88):** the release's `SHA256SUMS` ends in a Unix line ending, so `sha256sum -c SHA256SUMS` works as it is; the showcase's seed step exits when it's done; the fake qBittorrent writes big files in an instant and outside its lock; `tools\stress\run.ps1` runs under Windows PowerShell 5.1.

## Design passes

- **Sign-in (item 98): a calm centre.** No sun, hills or glass: the stacked lockup and the tagline over one centred form on flat ink. The media-server buttons name what is connected ("Continue with Plex"), and the line under them names only those servers. Signed out and session ended look the same, and so does setup's welcome.
- **A forgotten owner password (item 98)** has a way back that needs the box itself: `stayarrwhile reset-owner` (in Docker, `docker exec -it stayarrwhile stayarrwhile reset-owner`). Never a web reset. See [install.md](install.md).
- **System · Health checks (item 100)** line up: a fixed status column with the symbol and word on top and the measurement small beneath, colour only on the symbol and word, and no button on a row that's fine. Updates remembers its last check across restarts ("● Latest · checked Fri 03:00").
- **Quiet hours (item 101)** is a noon-to-noon strip, so the night reads as one band, with From and To dropdowns in half hours and a line that says where things stand. The help text is right now: storm warnings wait, unless you send them at once.
- **The episode list (item 103)** has room for its titles: picture, title on at most two lines, the date and a two-line summary, then where it stands. What the season shares is said once above the list, a row says only what differs, subtitles are a count, and quality is in plain words ("1080p web"). The stills were never sent by the API; they are now, and a missing one shows the series' backdrop or a numbered tile.

## The new look (F28)

The anchored sofa: a sofa on a wave, with the wordmark in lowercase Fraunces ("arr" in brass italic, the i of "while" a brass anchor) and the tagline "Drop anchor. Stay a while." In the app's header, the browser tab, the PWA icons, the README and the organisation page.

## More fixes

- **Item 76:** the search's list no longer shows build-phase numbers ("phase 4") beside its places.
- **Item 84:** Files and naming's root-folder cards keep their width between 1360 and 1600 px, and paths wrap at "/".
- **Item 89:** the setup welcome's heading no longer shows the focus ring as the page loads (Tab still shows it).
- **Item 92:** the Harbour board says "in the last day", each card says "today 14:56" or "yesterday 22:20", and an upgrade says "◐ Upgraded · REPACK" and is counted apart from new arrivals.
- **Item 94:** every "On this page" link, the skip link and Requests' link stay on their page, under a URL base too. They used to open Home.
- **Item 96:** on a phone held upright, tapping a search result that isn't in the library opens its preview with **Add**, and **Back** keeps the results.
- **Item 99:** no page shows an empty divider-coloured box any more (a shared `DividedGrid`; Connections with one media server was one).
- **Item 106:** the weekly digest's hour is a dropdown, like quiet hours' From and To, and an episode with no picture says its number once, on its tile.
- **Items 81 and 82** (found by CI): a job's latest progress is always written, and the refused-subtitle test waits for the app, not the fake.

## Upgrading

- **Two database migrations** run by themselves at start, after the usual backup:
  - 00020 rebuilds the History table with one more kind of line ("changed", for bulk changes). Every row, column and index is kept.
  - 00021 adds Found on disk.
- **New setting to look at:** Files and naming · **Found on disk**: Off, Ask me (the default) or Automatic.
- Install as usual (Docker: pull and restart; Windows: unzip the bundle over the old one).
- **Checking a download:** `sha256sum -c SHA256SUMS` now works without `tr -d '\r'` (item 77). The signature check is the same as for v0.4.0.
