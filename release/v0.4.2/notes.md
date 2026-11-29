**The first release for friends.** New here? Start with the [README](https://github.com/StayArrwhile/StayArrwhile#readme): what to install on, how, and how to check the download. This is a pre-release alpha, so please [report what you find](https://github.com/StayArrwhile/StayArrwhile/issues/new/choose).

**Download:** `stayarrwhile-v0.4.2-windows-amd64.zip` (the Windows installer and the Docker image, for any amd64 Docker host). The other files check it: `SHA256SUMS` and its signature, the security report and the SBOMs.

These notes cover v0.4.2 and the v0.4.1 release before it, since this is your first build.

## New in v0.4.2

v0.4.2 is the same app as v0.4.1, made ready for other people's homes, plus two fixes. The database is the same as v0.4.1's.

- **The installer suggests nothing in particular.** When it asks for your media folder, it shows an example, `//nas/share/Media`: type your own NAS path in the `//server/share/folder` form. The share user name's example is `you`, or `NAS\you`. The bundle's README and the popular-albums script use neutral examples too.
- **Every release checks itself before it's signed.** It reads everything that ships (the bundle, opened; the security report; both SBOMs; the image's program and settings) and stops if it finds a home-network address other than the app's own placeholders, a Windows profile folder, or anyone's personal details.
- **The upgrade test runs the installer as you do,** so a question it shouldn't ask fails the release.
- **Fixed: the banner on Films and Series could land on the wrong slide.** Next then Previous in quick succession, while the first change was still moving, could end on Next's slide. It now always ends on the slide you asked for.
- **Fixed: a replaced indexer could clear its successor's rest.** Delete an indexer and add another while a search was still out on the first, and the new one could take over the old one's answer: a success there cleared a rest the new indexer had asked for after a "too many requests". Answers about an indexer that's gone are now dropped.

## New in v0.4.1

v0.4.1 brings two library tools, design passes for four screens, a new look, and a round of fixes from real use.

- **Select many and change them together:** pick titles in Films, Series and Music and change their quality profile, monitoring or subtitle profile, search for them, refresh them or remove them. Every change asks first, in words.
- **Found on disk:** folders and loose files in your root folders that no title owns are found, with a suggested match, to add, match or ignore.
- **Fixes**, first among them: a complete album could be downloaded again after a daily refresh.
- **Design passes:** sign-in, System's health checks, quiet hours and the episode list. **The new look:** the anchored sofa.

## What v0.4.1 does by itself

| What | How it works (and how to change it) |
|---|---|
| An album whose files fit another edition than MusicBrainz's favourite (a 15-track album with more 17-track editions) | It keeps the edition its files complete. Only you change a complete album's edition (its edition list), and a pinned edition's missing tracks stay wanted |
| Your root folders | The disk scan lists each root folder, **reading only**, and keeps what no title owns under **Found on disk** (Ask me). It adds nothing by itself. **Off** under Files and naming stops it looking; **Automatic** adds the sure matches, never moving a file |
| A weekly digest routed to no channel | It isn't sent, and System says "Weekly digest · ▲ Not sent" until a channel gets it |
| OpenSubtitles with a VIP account | Searches carry the sign-in, and a refusal signs in again once before anything rests |

## New: select many and change them together

- **What can change together:** the quality profile, monitored on or off, the subtitle profile, search now, refresh, and remove from StayArrwhile (keeping the files, or with them to the recycle bin).
- **Every change asks first.** The dialog says what will happen, in words, before anything changes: "Move 40 films from Any (Films) to HD-1080p?", what follows and how fast, the first few titles and "and 35 more", what's skipped and why ("3 are already on HD-1080p"), and any cost (searches, downloads, files deleted). A profile change names the new cutoff in plain words ("films below its cutoff (1080p Blu-ray) go first"). The button names the action ("Move 40 films"); Cancel has the focus. Removing files says their size and asks you to type the count.
- **Undo for a few minutes** after a change of profile, monitoring or subtitle profile.
- **History and Activity say what happened:** a History line on each title, and one line in Activity ("Moved 40 films to HD-1080p").
- **No search storm:** after a profile change, films below the new cutoff go first in the upgrade search, at its usual pace.
- **Move titles… on a profile** (Settings · Profiles) moves every film or series on it in one go. It's also how a profile in use is deleted.

## New: Found on disk

- **What it finds:** a folder, or a video file loose in a root folder, that no title and no known file owns. It leaves out the NAS's and the system's own folders, the recycle bin and samples. Each gets the title and year read from its name, and a suggested match from TMDB with how sure it is.
- **What you can do:** **Add** it as the suggestion, **Match to…** another title, or **Ignore** it. Adding links the files where they are. A loose file goes into a folder of its own, named by your naming rules, only if you switch that on: it's the only thing on disk Found on disk ever changes.
- **Series:** a series folder's episode files are matched by their names, and only those episodes are monitored, so nothing missing is searched for until you say.
- **Where it shows:** its own page (Needs you's card and ⌘K open it, with **Look now**), and a title's page: a film whose file is on disk says "◐ On disk, not in the library" and offers **Add from disk** in place of Add, so it isn't downloaded again.
- **The Radarr and Sonarr APIs** report the real unmapped folders.
- **Not yet:** adding music found on disk (it is listed), and "On Plex" on a title's page.

## Fixes

- **A complete album is never downloaded again because a refresh switched its edition.** Each import switched the album to the edition its files fit, without pinning it, and the daily refresh switched it back to the edition MusicBrainz lists most. Now an album with files keeps the edition they complete, a release of the same quality is "cutoff already met", and the missing search puts an album back on the edition its files complete without searching.
- **OpenSubtitles VIP accounts keep searching.** A VIP account's own host refuses calls without the sign-in token, and searches were sent without it. Now they carry it. A refusal there signs in again once, then falls back to the usual address. After an hour's rest the provider signs in afresh, and while every provider rests, the scheduled run searches nothing and says why.
- **Subtitle searches skip music files.** Album imports handed their track files to the subtitle search, which ended in an error. Now only films and episodes are searched.
- **Quality profiles can be deleted.** A profile in use is refused with what holds it ("1 series uses this profile, and Sam may request with it"), and **Move them to…** moves it all first: titles, open requests, the people allowed it, and the defaults.
- **A weekly digest routed nowhere says so** (above), and the digest settings offer **Send it to Discord** (the first channel set up). It asks first; it never routes the digest by itself. The digest's new content comes in a later release.
- **Checking a download:** the release's `SHA256SUMS` ends in a Unix line ending, so `sha256sum -c` works on it as it is.

## Design passes

- **Sign-in: a calm centre.** The stacked lockup and the tagline over one centred form on flat ink. The media-server buttons name what is connected ("Continue with Plex"), and the line under them names only those servers. Signed out and session ended look the same, and so does setup's welcome.
- **A forgotten owner password** has a way back that needs the machine itself: `docker exec -it stayarrwhile stayarrwhile reset-owner`. Never a web reset. See the README.
- **System · Health checks** line up: a fixed status column with the symbol and word on top and the measurement small beneath, colour only on the symbol and word, and no button on a row that's fine. Updates remembers its last check across restarts ("● Latest · checked Fri 03:00").
- **Quiet hours** is a noon-to-noon strip, so the night reads as one band, with From and To dropdowns in half hours and a line that says where things stand. Storm warnings wait, unless you send them at once.
- **The episode list** has room for its titles: picture, title on at most two lines, the date and a two-line summary, then where it stands. What the season shares is said once above the list, a row says only what differs, subtitles are a count, and quality is in plain words ("1080p web"). Episode stills now show, and a missing one shows the series' backdrop or a numbered tile.

## The new look

The anchored sofa: a sofa on a wave, with the wordmark in lowercase Fraunces ("arr" in brass italic, the i of "while" a brass anchor) and the tagline "Drop anchor. Stay a while." In the app's header, the browser tab and the app icons.

## More fixes

- The search's list no longer shows internal build numbers beside its places.
- Files and naming's root-folder cards keep their width between 1360 and 1600 px, and paths wrap at "/".
- The setup welcome's heading no longer shows the focus ring as the page loads (Tab still shows it).
- The Harbour board says "in the last day", each card says "today 14:56" or "yesterday 22:20", and an upgrade says "◐ Upgraded · REPACK" and is counted apart from new arrivals.
- Every "On this page" link, the skip link and Requests' link stay on their page, under a URL base too. They used to open Home.
- On a phone held upright, tapping a search result that isn't in the library opens its preview with **Add**, and **Back** keeps the results.
- No page shows an empty divider-coloured box any more.
- The weekly digest's hour is a dropdown, like quiet hours' From and To, and an episode with no picture says its number once, on its tile.
- A job's latest progress is always written.

## Upgrading from an earlier build

From v0.4.1, nothing changes in the database. If you had a build before v0.4.1:
- **Two database migrations** run by themselves at start, after the usual backup: one rebuilds the History table with one more kind of line ("changed", for bulk changes), keeping every row; the other adds Found on disk.
- **New setting to look at:** Files and naming · **Found on disk**: Off, Ask me (the default) or Automatic.
- Upgrade as the README says: on Windows, run the new bundle's `install.cmd`.
