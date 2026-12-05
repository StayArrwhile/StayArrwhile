# StayArrwhile v0.4.4 (pre-release)

v0.4.4 is **a fixes-only release**. A review of the code v0.4.3 added (item 152) found 26 bugs, each one proved by a failing test or traced step by step. More than ten bugs found means the next release fixes only, so the two features planned for v0.4.4 (F19 and F20) move to v0.4.6. All 26 are fixed here, security and data loss first, along with the code audit's three open questions (items 149–151) and what the owner found on a real install. A check of v0.4.3's own fixes found seven that missed a case (marked **Finished** below) and six that caused a new bug (each says it came with v0.4.3). Every fix now comes with a test over its whole class, not just the case that was reported.

- **Security fixes:** the API key could still act as the owner in one more way, which finishes v0.4.3's fix. A sign-in racing a password change kept its session. Household accounts could see where a title was moving, and play links for films above a kid's limit. Details below, in plain words.
- **No more losing data by accident:** a cross-seeded torrent lost its files when its twin was cleaned up, one failed request to the client could delete torrents still seeding, and a subtitle written during a move could be deleted.
- **Fewer unwanted downloads:** a film grabbed again while its import finished, titles "moved" off a share that wasn't mounted, Blu-rays recorded as HDTV, albums already in an artist's folder, and the last episode of a season TMDB renumbered. All fixed.
- **Films whose original language isn't the one they're spoken in (item 174):** Snowpiercer's original language is Korean, though it's mostly in English, so every release that didn't name a language was "Wrong language: Korean", and nothing was grabbed. A release that names no language is now judged as a guess, and the import checks the file's own audio.
- **Music:** Various Artists is never added whole (item 161), an album folder dropped straight into the Music folder is read as an album (item 155), and adding an artist takes in the albums already in its folder (item 148).
- **Guard rails (F35 stage 2):** a test calls every API route as every kind of account, everything that writes a title's files takes the title's turn, the test fakes are checked against the real services, and no file can grow past its size.

It's still a pre-release, for testing on your own setup, not 1.0. The [v0.4.3](release-notes-0.4.3.md) and earlier notes still apply in full.

## Read this first: what changes on its own

| What | Before | Now (and how to keep the old way) |
|---|---|---|
| The API key | v0.4.3 made it an admin, never the owner, but it could still start Connect Plex, which linked a Plex account to the owner | Connect Plex needs a person signed in. A script that used the key for it is refused, with the reason: connect Plex signed in |
| A release that names no language (item 174) | Taken to be in the title's original language, and turned down as "Wrong language" when that wasn't the profile's | Judged as a guess. It passes when the language the profile wants is the title's original language, or one TMDB says it's spoken in, or English while the title's spoken languages aren't known yet (English releases rarely say so). A refusal says what's known: "Names no language, and Parasite is in Korean; profile wants English". Files you already have aren't judged again on a guess, and custom formats score as before, the way Radarr's do |
| The audio of a film or episode being imported (item 174) | Not checked | Read before the file is placed. When every audio track names a language and none is one the profile wants, the import is held: "Import held: the audio isn't English". With **Held-up imports** on Automatic (the default), the download is removed with its data, blocklisted and searched again, and Activity says why. To decide yourself, pick **Ask me** or **Off** in Settings · Autopilot · Held-up imports: the card waits in Needs you, with **Import anyway**. Untagged and commentary tracks don't count, and a file that can't be read is never held |
| Subtitles for a file whose audio isn't tagged ("Only what I can't understand") | Chosen by TMDB's original language | Unchanged, on purpose (item 178): an untagged Snowpiercer still gets full English subtitles, which you can turn off. Going by the spoken languages instead would give a Korean or French film with untagged audio forced subtitles only |
| An import whose file name is already another title's file | It replaced that file: the other title's file went to the recycle bin, and that title was wanted again | It waits in Needs you, "Import paused: that file name is taken", naming the title that holds the file and how to make the names differ. The autopilot doesn't retry it by itself |
| A season TMDB renumbers (item 150) | Each file stayed on its old number, now another episode, and the season's new last episode was downloaded again | The episode moves to its new number with its file, monitoring and history. The file keeps its old name on disk for now (see Known issues) |
| A search for a title whose files are being imported or moved (items 157, 176) | It asked every indexer and then said busy, and a search could grab a film again while its import was finishing | A search waits up to 30 seconds for an import or another search of that title. Past that (a long copy or move), it leaves the title for its next pass without asking any indexer: "Its files are being imported or moved right now". A grab by hand, or picking an album's edition, says "Busy right now" |
| A grab by hand that the engine refuses (item 163) | "Couldn't grab the release", with "Check the download client" | It says why ("Not for this film", with the reason) and offers **Pick another release**. Only a client that really failed is pointed at the client |
| Emptying the recycle bin (item 177) | Files only: every recycled title left an empty folder behind for good | The folders it leaves empty go too, only inside the bin. The bin itself, a folder with a file in it, and a folder changed in the last hour stay. Empty now says "Removed 3 files and 2 empty folders." |
| Adding an artist (item 148) | Its albums came from MusicBrainz, and the ones already in its folder were wanted and downloaded again | Every artist refresh, the first one included, takes in the album folders already there, where they are. A complete album isn't wanted; a partial one waits for its missing tracks. Nothing on disk is written |
| Various Artists (item 161) | Added whole: MusicBrainz's first 2,000 compilations, near random, read for minutes | Never added whole. Music's Add refuses it and points to Found on disk, which adds a Various Artists folder's compilations one at a time, matched by their tags, title, track count and lengths. Disc folders are one album, and what matches nothing stays listed, with why. One already in the library reads only the compilations it holds |
| An album folder straight in the Music folder (item 155) | Taken for an artist's folder, so that artist's later albums would download into it | Read as an album ("This looks like an album: Painkiller (1990), Judas Priest"). Add puts the artist in a folder of its own and records the album's files where they are |
| Lower the bar on a profile with upgrades off | It took the lower quality and kept it for good | Left out. The title page offers nothing to lower there, and the profile editor says why |
| Lower the bar's 14 days | Counted from when a title was added or aired, so a title that had only just lost its file was lowered at once | Counted from the latest of added, aired and when its file went. A series' fallback takes only episodes that have waited themselves. Files that went before this upgrade count as before |
| A film release with no year (item 149) | Taken when the library held one film of that name, even when it was most likely the remake | Taken only when the indexer's id names the film, or when neither the library nor TMDB has another film of that title. If TMDB can't be asked, it's refused. Such a download grabbed before the upgrade is held at import, with the reason and **Import anyway** |
| Home's Indexers instrument (item 165) | "2 of 6" over "● All 6 answering": four places counted four ways | One rule everywhere: answering means healthy, slow, failing but still asked, at its hourly limit, or resting for a rate limit. Switched-off indexers are left out of the totals and named apart ("· 1 switched off"), on Home, System health and the weekly digest |

## Security fixes, in plain words

Each needed an account you had given someone, the API key, or a password someone already had. Each now has a test that failed before the fix.

- **The API key could still act as the owner, one more way (finished).** v0.4.3 stopped the key passing owner-only checks, but Connect Plex, started with the key, linked the Plex account that approved it to the owner, and that Plex account could then sign in as the owner. Now Connect Plex needs a person signed in, and links the Plex account to that person. The test that the key never acts as the owner covers it.
- **A sign-in in progress could outlast a password change.** Someone signing in with the old password at the moment it was changed, set or reset could still get a session, after the change had ended the others. Now a session is made only if the password is still the one that was checked.
- **Members and kids could see where a title was moving.** While a film or series moved to another root folder, its page gave household accounts the destination folder's path. This came with v0.4.3's moving titles. Now it's hidden, and a test walks every household answer for a moving title for any path, so a new field can't leak one.
- **A kids account could learn that a film above its limit was on your Plex or Jellyfin.** Play links for a title outside the library skipped the title page's checks, so a request made by hand got them. A member without Discover could do the same. Now play links follow the title page's rules: Discover, or the library page for a title you have, and for kids, the age limit.
- **Approving or declining someone else's request** read the request before checking the "approve other people's requests" permission. It wasn't a way in: a member without the permission was still refused, only with the wrong words. Now the permission comes first, as on every other route.
- **Every route is checked for every kind of account.** A new test calls all 286 API routes as 14 kinds of caller: signed out, a kids account, members with each page, a member who may decide requests, an admin, the API key and the owner. A refusal must come before anything is read or changed, and a route added without a rule fails the tests. Apart from the approval order above, every route already answered as it should.

## Data loss, fixed

- **A cross-seeded torrent lost its files.** When the client dropped an imported torrent by itself (its share limit), the clean-up deleted its folder, though another torrent with the same files was still seeding from it. This came with v0.4.3's new clean-up. And when seeding ended, the client was asked to delete the torrent with its files from under such a twin (that half is older). Now the client is asked about everything it holds, in every category, and the files stay if anything uses them. If it can't say, nothing is deleted.
- **Finished: one failed request to the client could delete torrents still seeding.** A download that has left its own category is looked for in every category. When that one lookup failed, every such download was taken as gone: an imported torrent still seeding had its folder deleted, and one still downloading failed and was searched again. A failed lookup now means "not known yet".
- **"Left in the download folder" offered data still seeding.** A one-file torrent in a folder of its own, the client's incomplete folder and SABnzbd's unpacking folders were listed as Unknown, so Remove deleted what they held. A folder is now the client's when any download's files are at it, in it or around it.
- **A subtitle written during a move was lost.** A subtitle placed or upgraded while its title's folder was copied to another disk went into the old folder, and the move then told you to delete it; an upgrade of the same size was deleted outright. Now StayArrwhile's own subtitle writes wait for the move, and before the title points at its new folder, one more pass copies anything new or changed.

## Fewer unwanted downloads

**Downloads and searches**
- **Finished:** a search could grab a film again while its import was finishing, because searches and imports each kept their own lock. Now one turn per title is shared by searches, imports, moves, subtitles and removals.
- Moving titles off a root folder that wasn't mounted pointed their files at the new folder without moving anything. The next disk scan dropped them as missing, and they were grabbed again. Now a title whose folder isn't there isn't moved: "its folder isn't there (is its disk or share mounted?)".
- A disk scan during a move on the same disk could forget a title's file, so the title read as missing and was grabbed again. A title being moved or imported is now left for the next scan.
- **Finished:** a video named for the film ("Northlight.2024.1080p.mkv") kept a source guessed from its name, so a Blu-ray grab was recorded as HDTV-1080p, below the cutoff, and grabbed again. Season packs did the same. The grabbed release's source now wins at the same resolution, in imports and in Found on disk.
- A custom format or profile changed while a re-score ran wasn't scored, and the old scores drove upgrades. A re-score now runs again until no change came in during it.
- A German dub with an episode title ("Pilot.German.720p") passed an English profile: the episode-title mask that came with v0.4.3 hid the language. A language word that ends the title is read as a language now. An episode really called "Going Dutch" is read as Dutch too, and turned down; **Override** takes it.
- **Finished:** a film release with no year was still taken when the library held one film of that name and TMDB knew a remake (see the table above).
- Lower the bar kept a lower quality for good on profiles with upgrades off, and lowered a title the moment it lost its file (see the table above).
- Delete on a custom format said "No profile scores it" for formats only music profiles score, and for every format on the Music tab, so a ban could go without a word. It now reads every profile, and says so when it can't check (item 151).

**Requests**
- Your **Add with…** on a title a member had asked for approved their request with their profile and options, so it was added in their quality, whatever you chose. Your choices now win, as with **Approve with…**.

**Music**
- A music refresh, the missing search's edition fit or an edition pick could undo an import's track links, so the album looked wanted and was grabbed again. Each now waits for the album's turn, and the missing search leaves an album being imported for its next pass.

**Subtitles**
- A subtitle search right after an import often missed the English track the file carries, or the release's own .srt, and asked the provider for one anyway.

## Other fixes

**Choosing releases**
- **Finished:** when the grab refused the release a search had picked (a torrent that had failed here, one its indexer wouldn't hand over, one the client turned down), the search failed, every later search picked it again, and the title waited for you. Now it moves on to the next accepted release, for films, series and albums. Only a release on the blocklist counts as a failed swarm; one that only disappeared from the client is grabbed again.
- A reissue dated after every same-titled album (a 2010 remaster of Peter Gabriel's 1977 "Peter Gabriel") went to the newest one, and the earlier album stayed wanted for good, with Override off. It's now placed by MusicBrainz's release dates. When they can't say, it isn't taken by itself, and Override stays open, with the reason.

**Downloads and imports**
- **Finished:** a blocked one-file torrent that the client removed with its folder stayed blocked for good, holding up every release of its title. It's now failed and searched again, as v0.4.3 meant.
- **Remove all imported** said "Freed 0 B" and kept leftovers changed in the last half hour, or dated ahead of this computer's clock, without a word, and **Look again** showed no sign it had looked. The half-hour wait came with v0.4.3. Now each waiting row says "◐ Waits" and why, Remove all imported says what it kept, and the section says when it last looked. A leftover dated more than a day ahead is a System health warning ("Download folder clock").
- A search asked for while one for the same title was finishing was lost: a Search on a title page, or a failed import's search again. It now runs once more, however often it was asked, within the indexers' limits and rests.

**Moving titles**
- Removing a title while its folder was being copied left an untracked copy in the new folder, which Found on disk offered back; with "keep files", the kept files were moved out of where you left them. Removing now waits a moment for an import, and during a move it's refused: "Remove it once Activity shows the move has finished." Undoing the request that added a title doesn't remove it mid-move either.
- A move cancelled while queued left its titles "Moving to …" until a restart, and refused another move.
- After a move ended, a film's page kept "◐ Moving to …", and Edit refused another move until the page was opened again.
- Edit series or Edit film, left open while its move ended, showed the old folder as picked, and Save, for any other setting, moved the files back.

**Indexers**
- A site's own request delay was timed from when each request left, so a slow answer let the next request in early. It now counts from the last answer, and such a site gets one request at a time, so a search there may take a moment longer (item 145).
- A magnet grab counted as a good call to the site: it cleared a failing site's errors, so the site never rested, and it showed as healthy.
- A grab of a release the site had taken down (404 or 410) rested the whole indexer, so a search couldn't move on to its next release. Only other failures rest it now.
- The storm forecast counted an indexer with one or two failures as unable to search, and warned of a coverage gap that wasn't there.
- **Finished:** Home's Indexers count (see the table above; System health's count was fixed in v0.4.3).

**Subtitles**
- Replacing a forced subtitle (one the sync moved by minutes, say) could leave the film "No foreign parts found", closed for good, when you'd only turned down one file. It now stays wanted.

**Requests, media servers and moving over from the *arrs**
- A library's extra folder (new in v0.4.3) took a refresh away from the library mapped to that folder, so Plex's "Films 4K" never saw a new 4K film. Every library holding the folder is refreshed now, on Plex and Jellyfin.
- Moving over from Overseerr or Jellyseerr: a carried user or request whose record failed under load stayed "carried" for good, and nothing was logged. It's now tried again 30 seconds later, without bringing anyone in twice.
- Moving over from the *arrs: the Series page filled only once every Lidarr artist had come in. Series now come first.

- A database write that failed under load was sometimes dropped without a word, and a read that failed part-way was taken for the end. Removing a film, a bulk remove or removing an artist could leave records pointing at files already in the recycle bin. Those now fail with the error, the artist and its file records go together, and two tests read the code for any database error thrown away (items 172, 175).

**The web pages**
- Any grab, import or music change re-ran an open album's or series' interactive search on every indexer ("Asking every indexer…"), and open lookups on MusicBrainz, and so did many of your own changes. This came with v0.4.3. A search you opened now stays as it is until you press Search.
- A page still loading when live updates connected could miss a change made just then, such as a new storm warning on the Forecast. It's fetched again once it loads.
- Several changes in a row could leave the Forecast without its storm warnings. A change made while the warnings are being worked out now runs them again.

## Behind the scenes

Nothing here changes how StayArrwhile runs on your server. It changes how each fix is held in place.

- **Every fix covers its class.** Each one names what it belongs to ("every clean-up that deletes", "every path that writes a title's files") and adds one test over all of it, not just the case reported.
- **F35 stage 2, the audit's lessons as tests:**
  - **The permission matrix:** each of the 286 API routes says who may call it, and a test calls every one as 14 kinds of caller (see Security).
  - **One turn per title:** searches, imports, moves, subtitles, removals, refreshes, disk scans and Found on disk take a title's turn before they write its files. A test finds every function that writes a title's files and fails on one that skips the turn. Turns are taken in one order, checked in every app test. A path that asks again for a turn it already holds no longer waits for good: it's told no at once, or, where it can't be told no, carries on inside the turn it holds, and either way an error is logged with where the turn was taken.
  - **Strict fakes:** the qBittorrent, SABnzbd and MusicBrainz stand-ins the tests use are checked against what the real services answer (field names and types, from their source and docs). They were kinder in three places, and named a one-file torrent by its folder where qBittorrent names the file.
  - **The rules written down:** ARCHITECTURE.md §13, each rule with the test that holds it.
  - **A size ratchet:** no hand-written file may grow past its size today, and a new one stops at 800 lines. Big files hid the audit's bugs.
- **Tests never reach the real plex.tv.** One test could create a real Plex PIN. The tests now point at a closed port unless they bring the fake.
- **Updates, proposed weekly by Dependabot from now on:** the SQLite driver 1.63.0 (its changelog read first: nothing changes for the database), goose 3.30.2, the image's Alpine 3.24, alass built with Rust 1.99, the web build on Node 26, Playwright 1.65.2 with its image, and 11 minor updates to the web's tools.
- **CI in tiers (F35 stage 1):** a quick check on GitHub's runners in about five minutes, the race and browser suites on the build PC after it, and the long runs nightly. Commit messages and a personal-details check run as git hooks. The build PC has one lock for CI and local runs, and refuses CI jobs while Docker's Resource Saver could stop them mid-build.

- **Caught before release.** A review of this release's own new code (rule 2, items 181 and 182) found bugs that no installed version ever had, and they're fixed here:
  - A release held back by the delay profile could be passed over for a worse one, grabbed at once, so the upgrade cost a second download. The search now waits for the held release, and a release reached after a refused grab is checked against the delay too (182.1).
  - After TMDB renumbered a season, a season pack could send a file it had just placed to the recycle bin, and then the import crashed and retried for good. The same could happen to an album whose tracks swapped names. Each new file now takes the old one it lands on there and then. An import whose placed file has gone says so in words instead of crashing (182.2, 182.3).
  - Delete, and Undo on a request that added a title, read the title before waiting for its turn. A file imported during the wait was left on disk, or a film that had just got one was removed. Both now read the title in its turn (181c).
  - Titles from before this release have no spoken languages until a metadata refresh, so an English profile could take untagged releases of a film really in another language; the import's audio check held each one, and on Automatic it was removed and searched again, a download every time, until the nightly refresh. An upgrade now queues that refresh once (181a).
  - The installer refused memory limits written the ways Docker allows ("1GB", "1.5g", "1GiB"), so an upgrade carrying one stopped with the wrong message, and it took a bare number, which Docker reads as bytes. It now reads a limit as Docker does and writes it the short way (181b).
  - Found on disk could wait for a title's turn for a whole move, then record files that had moved or been recycled since it looked. Add hung its page for the move. Three loops over an artist's albums waited 30 seconds for each busy one, so a 300-album artist being moved stalled them for hours. A busy title is now left for the next look, Add says "Being moved" after 5 seconds, and each file is checked once the turn is taken (182.4, 182.5, 182.6).
- **The build PC:** the pre-flight links the app's test binary once and waits for free memory before its heavy steps, logging what it had, so a run straight after a CI build no longer fails to link. A stopped run no longer keeps the build PC's lock (items 170, 171).

## Known issues

- **A renumbered episode's file keeps its old name (item 173).** When TMDB renumbers a season, the episode now moves with its file, but the file isn't renamed: "Undertow - S01E02 - The Lamp Room.mkv" serves S01E03, and Plex or Jellyfin show it as E02. Renaming moves files, so it isn't in a fixes-only release, and it isn't scheduled yet. Meanwhile, an import that would land on such a file waits in Needs you ("that file name is taken") instead of replacing it: turn on **Rename imported episodes**, or add {Episode Title} to the episode pattern (Settings · Files and naming), then **Try again**.
- **Custom formats with a named language** (TRaSH's "Language: Not English", for example) still take a release that names no language to be in the title's original language, as Radarr's do. So such a format can still refuse an untagged release of a film like Snowpiercer by its score. Only the profile's language rule changed (item 178, looked at again in v0.4.5 or later).
- **Found on disk adds one folder at a time.** "Add all sure matches" (item 162) moved to v0.4.5.

## Upgrading

Double-click `install.cmd` from the new bundle, as before. It backs up first, because the database changes, and asks nothing (unless your `docker-compose.yml` has lines of your own, as before). The migrations run by themselves at start:

- **00033:** when a film, episode or track lost its file, so Lower the bar waits from then. Files that went before the upgrade have no date, and their titles count from when they were added or aired, as before.
- **00035:** the languages each film and series is spoken in, from TMDB. Each title gets them at its next metadata refresh, which 00036 queues at the first start after the upgrade. Until then, a release that names no language is judged by the original language or English, and an import for a profile that wants the original language isn't held on a guess.

- **00036:** marks one metadata refresh due when the library has titles without their spoken languages, so they get them at the first start after the upgrade rather than at the nightly refresh. Without a TMDB key it waits until one is added. A new install is never marked.

There is no 00034: the number was never used.

**The memory limit (item 123):** an upgrade used to write `mem_limit: 512m` into `docker-compose.yml`, losing a limit you had raised by hand. The limit now lives in `.env` (`STAYARR_MEM_LIMIT`). This upgrade carries a hand-set one over and says so, and `install.cmd -Reconfigure` asks for it. A limit is read the ways Docker writes them ("512m", "1g", "1GB", "1.5g", "1GiB") and needs a unit and at least 6 MB. StayArrwhile itself uses about 100 MB, so 512m is plenty; 1g gives big subtitle syncs room.

**Settings to look at:**
- Settings · Autopilot · **Held-up imports**: on Automatic, an import whose audio isn't a language its profile wants is removed with its data and searched again.
- Settings · Files and naming: with **Rename imported episodes** off, or no {Episode Title} in the episode pattern, an import onto a renumbered episode's file waits for you.
- A Various Artists added whole before this release keeps the compilations it brought in, though its refresh now reads only the ones it holds.

**Scripts that use the API key** to connect Plex must do it signed in instead.

## Checking the download

`SHA256SUMS` lists every file that ships, and `SHA256SUMS.sigstore.json` is its signature:

```
sha256sum -c stayarrwhile-v0.4.4-windows-amd64-SHA256SUMS.txt
cosign verify-blob --key cosign.pub --bundle stayarrwhile-v0.4.4-windows-amd64-SHA256SUMS.txt.sigstore.json --insecure-ignore-tlog=true stayarrwhile-v0.4.4-windows-amd64-SHA256SUMS.txt
```
