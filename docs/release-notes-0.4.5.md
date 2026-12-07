# StayArrwhile v0.4.5 (pre-release)

v0.4.5 is **the repair release**, and the first one built in the open. 1337x's sizes were being read as a few bytes (#184), so size limits and size formats never applied to them, and releases of 20 GB and more, some of them AI upscales, were grabbed as upgrades over good files. Most of this release makes sure that can't happen again, from any site, and helps you find and replace what it brought in. A review of everything that changed since v0.4.4 then found 26 bugs, each one proved by a failing test or traced step by step: 16 in this release's new code, 10 older. 25 are fixed here; the last affects only how the Nightly's images are published, and its fix is planned for v0.4.6. More than ten bugs found means the next release fixes only, so **v0.4.6 is a fixes-only release**; replacing many files at once, the weekly autopilot report and download windows come after it.

- **No more giant grabs from a misread size (#184):** every built-in site's sizes are read as the site shows them, or taken as unknown. A release whose size isn't known isn't grabbed by itself when your profile limits size, and a new check stops a download its profile refuses once the download client knows its real size.
- **AI upscales and interpolated films aren't grabbed:** two new formats score them -10000 in your profiles, and a "2160p" that names no source ranks below a real Blu-ray.
- **Safer upgrades:** a repack counts only from your file's own group, a word in a title isn't a proper, and a file you keep as it is stays as it is.
- **Doesn't fit, and Replace (new, #195):** finds the files already in your library that break their profile, says why, and replaces them one title at a time with a copy that does.
- **The music inbox (new, #93):** drop unsorted music in, and it comes out filed into artist and album folders. Off by default.
- **Add all on Found on disk (#120)**, and **RuTracker**, built in but hidden until someone with an account checks it (#94).
- **Security:** behind a reverse proxy in a container of its own, a stranger could lock everyone out of signing in. **Trusted proxies** fixes it.
- **No more losing data by accident:** the VPN guard's resume could still end a torrent's seeding (#5, finished), and the download folder's clean-up could delete a folder that held other files.
- **Images to pull:** the first release on Docker Hub and GitHub's registry, for amd64 and arm64, signed.

It's still a pre-release, for testing on your own setup, not 1.0. The [v0.4.4](release-notes-0.4.4.md) and earlier notes still apply in full.

## Read this first: what changes on its own

| What | Before | Now (and how to keep the old way) |
|---|---|---|
| A release whose size isn't known | Taken like any other: size limits and size formats skipped it, as in Radarr | When the profile limits size (the factory quality sizes do, for almost every quality, as does any size format the profile scores), a film or episode release whose size isn't known isn't grabbed by itself: "Size unknown: … can't be checked against the size limits for WEBDL-1080p …". The release list shows "size unknown", and **Override** still grabs it by hand. That covers a site that gives no size, a size that can't be read, and a film or episode under 1 MB, which is taken as a misreading. With no size rule in the profile, it's taken as before. Music isn't judged this way |
| World-In-HD, and about a hundred other built-in sites that fill in a size | Their made-up sizes were read as real: "512 MB" for every release on showRSS, MVGroup and the NexusPHP sites, or for an EZTV row with no size; World-In-HD's "5GB" for every 1080p film and "20GB" for anything 2160p | Taken as size unknown, so under size limits they're grabbed by hand only (above) |
| A title TMDB gives no runtime | No size limits at all: a 300 GB and a 50 MB Bluray-1080p alike | Judged over the runtimes it most likely has: the minimum on the shortest (a film 30 minutes, an episode 5), the maximum on the longest (a film 180, an episode 120). The reason says so |
| **Sizes the indexer got wrong** (new, Settings · Autopilot) | Nothing looked at a size again once the download client knew it | As soon as the client reports a download's real size, the release is judged again at that size. **Automatic on new and existing installs:** a download your profile refuses at its real size is removed with its data, blocklisted and searched for again ("44.4 GB, not the 8.6 GB the indexer showed: your profile … refuses it at that size"). It asks you instead after three of one title in 30 days, for a release you grabbed by hand or chose to keep, for a private tracker's torrent when Stuck downloads leaves those alone, and for downloads already in the queue when you upgrade. To decide each time, pick **Ask me**: the download is paused, with **Remove and search again** and **Keep downloading** in Needs you. **Off** leaves it to the import's check (below) |
| A release you grab by hand over a refusal | Went in at whatever size it turned out | Goes in, kept as it is, when the file is the size the release said. A refusal you took over its size or its formats holds only at that size and score: more than 5% bigger, or scoring lower, it waits at the import for you to decide. The size check never removes it by itself |
| An import whose file doesn't fit its profile | Went in | Waits in Needs you, "doesn't fit", with why, **Block and search again** and **Import anyway** (which keeps it as it is). In a season pack, the episodes that fit go in and one that doesn't is left out, with a line in History. The autopilot doesn't retry it by itself |
| A file you keep as it is | (new) | **Keep this file**, Import anyway, a release grabbed by hand over the same reasons, and files added from Found on disk are kept. While a kept file doesn't fit its profile, nothing is an upgrade over it: it counts as meeting its cutoff, the upgrade search and RSS leave it alone, and a search says why ("You keep your Bluray-1080p as it is…"). **Stop keeping it** on the title's page undoes that. A kept file that fits is upgraded as any file is |
| The new **Upscaled** and **Interpolated** formats | AI upscales read as true 2160p and were grabbed as upgrades over real Blu-rays, and "WBDL" read as HDTV | Every film and series profile gets Upscaled at -10000, and every film profile Interpolated at -10000, below their minimum score of 0. A profile that already scores a format of either name keeps its score, and a format of your own by either name is used as it is. A one-time notice in Needs you names the profiles (**Open Profiles**, **Got it**). The library's files are scored again at the first start, so an upscaled file already there shows under Doesn't fit. To take such releases, set the format's score to 0 in Profiles: for a film really shot at a high frame rate, set Interpolated to 0 (a name that says HFR isn't counted as interpolated) |
| A "2160p" release that names no source | Ranked as 2160p, above any 1080p | Ranks just below a named Bluray-1080p, and isn't an upgrade over a file whose source is known. It still fills a title with no file. A release group called UHD no longer makes a release 2160p |
| A PROPER or REPACK of your file's quality | Replaced your file, whatever its group and its score | A repack counts only when it's by your file's own group, as in Radarr. A proper, which fixes another group's release, counts from any group. Neither counts when it scores lower than your file, and each refusal says why. Words in a title ("The.Proper.Film.2024", "A.Proper.Send.Off") aren't revisions |
| An episode TMDB renumbers | It moved to its new number with its file, but the file kept its old name, so Plex and Jellyfin showed the old number | With **Rename imported episodes** on (Settings · Files and naming), its file takes its new name once the new numbering has held for 12 hours, with its subtitles and artwork, and a line in History. Never over another file: what holds a renaming back is on the System screen, with what to do. **Files renumbered while you ran v0.4.4 keep their old names**: they moved before this release could mark them. They still belong to the right episode, so nothing is downloaded again; only the name on disk is the old one. Leave them, or replace the episode when a better copy comes. Don't rename them outside StayArrwhile: the next disk scan would take the old name as missing |
| Left in the download folder (Activity, and its autopilot) | A folder holding a download's files counted as that download's, so Remove all imported, and the autopilot on Automatic every 6 hours, could remove it whole, other files and all | Only a download's own entry is listed: its file, or a folder named after it holding only its files. **A finished download's folder that isn't named after it** (a tag after the title, as 1337x's often have, or another name) **isn't cleaned up automatically**: Activity shows it under "Not looked at", to delete by hand. v0.4.6 takes a tagged folder as the download's own again |
| Moving or renaming a library file | A move onto a name that was taken replaced what was there | Refused, keeping both, and it says so: imports, the recycle bin, moving titles to another root folder, Found on disk and backups |
| Behind a reverse proxy: X-Forwarded-Host | Believed from any address while **Trust reverse-proxy headers** was on | Believed only from 127.0.0.1 and the proxies listed in the new **Trusted proxies** (Settings · General · Security, or `STAYARR_TRUSTED_PROXIES`). Behind a proxy that rewrites the host, list the proxy's own address there, or set the **Public URL** (Settings · General · Server). An empty list means loopback only, as before |
| The Radarr and Sonarr API (`/api/v3`): a PUT whose id isn't a number | A custom format PUT made a new format, a profile PUT was taken as a new profile, and a quality definition PUT saved whichever definition its body named | Refused with 400 ("The id in the address must be a whole number, such as 3. Use an id from the list."), and nothing is saved. A GET answers 404 |
| The indexer definitions | Built into the program | They ship as their own folder, `indexer-definitions/`, under their own licence (GPL-2.0, from Prowlarr/Indexers and Jackett). The image carries them: nothing to do. **Running the program outside the image** (built yourself): keep `indexer-definitions/` beside it, or set `STAYARR_INDEXER_DEFINITIONS`. If they're missing, the Indexers page says so in plain words, and Torznab and Newznab indexers still work |
| A film release with no year that could be another film of that name | Refused as not this film, which Override can't take | Refused as one that can't be told apart, which **Override** can take. Still never grabbed by itself, and its import doesn't ask the same question again |
| Found on disk on Automatic | Never added music | Also adds artist folders that MusicBrainz has exactly one artist for, following only the albums on disk, so nothing else downloads |
| **Files that don't fit** (new, Settings · Autopilot) | (new) | Every film and episode file is checked against its profile once after the upgrade, and again when a profile, format or quality size changes. On **Ask me**, the default, one Needs you card names those that don't fit, with a link to the Doesn't fit filter. **Off** says nothing. Nothing is replaced by itself |
| The music inbox | (new) | **Off by default**: nothing is read or moved until you pick Ask me or Automatic |

> **After upgrading, if you changed things because of the 1337x size bug (#184):**
> - Switch 1337x, and any other built-in indexer you turned off, back on (the Indexers page).
> - Turn **Upgrade until cutoff** back on in each profile you turned it off in (Profiles).
> - Put **Left in the download folder** (Settings · Autopilot) back on Automatic if you set it to Ask me or Off: it now removes only a download's own entry.
> - Quality-size minimums you added as a stopgap can stay or go: sizes are read right now.
> - Then open Films and Series with the **Doesn't fit** filter. What the bug grabbed is there, with why, and each title's **Replace** finds a copy that fits. The files those grabs replaced went to the recycle bin, so look there before it's emptied.

## Security fixes, in plain words

- **Behind a reverse proxy in a container of its own, a stranger could lock everyone out.** This one needed nothing but the address of your sign-in page. **Trust reverse-proxy headers** believed only a proxy on 127.0.0.1, but the usual Docker set-up puts Traefik, Caddy or Nginx Proxy Manager in a container of its own, so every visitor looked like the proxy. The sign-in lockout, which counts per address, counted everyone together: someone guessing passwords locked the owner out too. The session cookie was never marked Secure on the HTTPS site, and the logs couldn't tell visitors apart. And while the switch was on, X-Forwarded-Host was believed from any address. Now:
  - **Trusted proxies** lists your proxies' own addresses (for example 192.0.2.10), and forwarded headers are believed only from 127.0.0.1 and those.
  - X-Forwarded-For is read from its end, past the trusted proxies, so a visitor can't choose their own address by sending the header.
  - A list that would trust everyone is refused: `0.0.0.0/0`, `::/0`, or a range wider than /8 for IPv4 or /16 for IPv6.
  - List the proxy's own address, pinned on a network of its own, not the Docker network's range: that holds the gateway, which Docker forwards some visitors from. [reverse-proxy.md](reverse-proxy.md) shows how.
- **Caught before release:** the household's search (Ctrl K) told a member which films don't fit their profile, and each file's score, which a film's page hides from them. It was never in an installed version. A new test walks every read a household member may make, and their live updates, for any sign of either.
- **Four more were in the project's own release pipeline**, not in the app, and none reached an install: see Behind the scenes.

## Data loss, fixed

- **Finished (#5): the VPN guard could still end a torrent's seeding.** v0.4.3 marked a torrent before the guard paused it, but the resume dropped the mark as soon as the client took it. A check that had read the client while the torrent was paused, and decided just after the resume, took it for finished, and "Remove after import" removed it with its files (bad for your standing on a private tracker). Now a resumed torrent stays marked until a check that began after the resume has seen it seeding again, or for a minute.
- **The download folder's clean-up could delete a folder that merely held a download's files.** "Left in the download folder" counted a folder as a download's when the download's files were anywhere inside it. So a folder holding one imported download and other files could be listed as imported, and removed whole by **Remove all imported** and by the autopilot (Automatic by default, every 6 hours). Now:
  - only a download's own entry is listed (see the table above);
  - every client is asked what it holds, and every category's folder is left alone;
  - the folders of a client that can't list them aren't looked at, and while a client doesn't answer, leftovers that seem no one's say they may be its downloads;
  - **Remove** looks again just before it deletes, and keeps what changed since.

  A one-file torrent was also listed twice, file and folder, and Remove on the file left the folder.
- **A move could overwrite a file that arrived at its destination.** Moving or renaming a library file used the system's rename, which replaces whatever has the new name (always on Linux, and on Windows as Go asks it to). Several places checked that the name was free, then renamed, which left a moment in which a file could arrive and be overwritten. On a network share that other programs write to, that moment is real. Every library move now refuses a taken name and keeps both. On SMB and FUSE shares it narrows that moment rather than closing it.
- **Import anyway on a season pack could replace better files of episodes its card never named.** The answer also let the pack's copies past the upgrade check, so a worse copy of an episode you already had went in over it, and the better file went to the recycle bin. The same could happen to a film whose better file arrived between the card and your answer. Now each answer settles its own card's check, and nothing else.

## Fewer unwanted downloads

**Sizes**
- **1337x's sizes were read as a few bytes (#184).** 1337x's results put a hidden copy of the seeder count straight after the size ("21.4 GB29"), and the size reader fell back to the bare number: 21 bytes. So a "Size: over 10 GB" format never matched, quality-size maximums and the free-space floor saw a few bytes, and 21 GB and 44 GB releases were grabbed, many as upgrades over good files. With the factory minimums, 1337x's HD releases were quietly refused as "Too small" instead. A no-break space before the unit did the same on any built-in site. Now the unit ends where the letters do, and any space may come before it.
- **Every other way a size was misread.** "3 files (21.4 GB)" read as 3 bytes, "x265 21.4 GB" as 265 bytes, "2024-11-20 21.4 GB" as 2,024 bytes, "1080p 21.4 GB" as 1080 PB, "21 400 MB" as 21 bytes, Cyrillic units and "gigabytes" as bytes, and "1.234,56 MB" as 1.23 MB. Seeders of "3.0" read as 30, and "1.2k" as 12. Each now reads as the site shows it, or as unknown, and the log says once per indexer when a film's or episode's size couldn't be read, with the site's own words.
- **An unknown size passed every size rule, made-up sizes were taken as real, and a title with no runtime had no size limits.** See the table above.
- **Nothing looked at a size again once the download client knew it.** The new size check (see the table above) stops such a download before it finishes.

**Upscales and fake 4K**
- AI upscales are read from the name: "AI Upscaled", "AI-Enhanced", "AI Remastered", "Topaz AI", "ESRGAN" and "RealESRGAN", "4KUpscale". A word a title can hold too ("Upscale", "Topaz") counts only after a resolution or source, so a film called "Upscale Living" isn't one, and "Not an AI upscale" isn't either.
- Interpolated films are read from "Interpolated", RIFE or SVP, or a film's 50 to 144 fps ("60fps", "1080p60"). A frame rate counts for films only, since live TV is broadcast at 50 or 60 fps.
- Names joined with underscores are read the same way.
- "WBDL" reads as WEB-DL, and "1080p60" as 1080p.
- A "2160p" that names no source ranks below a real Blu-ray (see the table above).
- Your copy, on a title's page, warns when the file in place is upscaled or interpolated.

**Upgrades**
- Another group's repack, or a proper scoring lower than your file, no longer replaces it (see the table above).
- A word in a film's, an episode's or a series' title ("The.Proper.Film.2024", "Undertow.S02E03.A.Proper.Send.Off", "Proper Manors") was read as a proper, so another group's copy of the same quality replaced a good file. Now only a tag after the title counts, as the release's PROPER or REPACK.

**Imports**
- An import checks that its file fits the profile, as the grab did (see the table above).

## New: Doesn't fit, and Replace (#195)

A file can be in your library that its own profile would refuse today: one grabbed while its size was misread, an AI upscale taken for 4K, or a file from before you changed the profile. The upgrade search only ever looks for something better, so such a file stayed for good.

- **The check.** Each film and episode file is read as a grab reads a release, against its profile as it stands today: the same formats, size limits and qualities, on its release name and real size. A file doesn't fit when its quality is one the profile doesn't take and no upgrade will replace, when it's more than 5% over its quality's size limit, or when formats scored below zero pull it under the profile's minimum score.
- **Why, in words:** "42.4 GB, which your "Size: over 10 GB" format scores -10000"; "Remux-2160p, above anything HD-1080p takes". Sizes are in the decimal GB the pages show.
- **Where you see it:**
  - a **Doesn't fit** filter on Films and Series, in Filters, with how many;
  - "▲ doesn't fit" in the line under a poster;
  - the reasons on the title's page, and on each episode's row of a series;
  - one card in Needs you (Settings · Autopilot · **Files that don't fit**, on Ask me by default), linking to the filter.
- **Replace, one title at a time.** On the title's page, **Replace** searches every indexer for the best copy that fits, with 5% to spare and a known size. It shows that copy's name, quality and size, how it compares with your file, and where your file goes (the recycle bin, as for an upgrade). It stays at your file's resolution unless you tick **Allow one step down** (2160p to 1080p, never further, never a DVD). On a series, each episode that doesn't fit has its own Replace, and a season pack replaces only when every episode's file doesn't fit. Afterwards the title's page says "Replaced on …, from …".
- **Keep this file** tells StayArrwhile you want the file as it is (see the table above). **Stop keeping it** undoes that.
- **Household accounts see none of it,** as they see no scores.
- **Not yet:** replacing many titles at once (Select mode, Replace all, or from the card), and replacing by itself, come in a later release, after v0.4.6's fixes.

## New: the music inbox (#93)

Drop unsorted music into a music root folder's `_inbox` folder, and StayArrwhile files it into `Artist/Album (Year)` folders, named as the rest of your library.

- **Turn it on** in Settings · Files and naming · **Music inbox**:
  - **Off**, the default: nothing is read or moved;
  - **Ask me**: albums are identified and planned, and filed when you say;
  - **Automatic**: albums it's sure of are filed after each look, and the rest wait in Needs you.
- **How it knows an album:** the files' own tags first (artist, album, track numbers, and MusicBrainz ids a tagger left), then the folder and file names, checked against MusicBrainz by track count, numbers, titles and lengths. So a 10-track folder isn't filed as the 12-track deluxe edition.
  - Sure: it's filed.
  - Unsure: it waits with its best guesses and why ("10 of 12 tracks match …"), each with **File as this**.
  - Not identified: it stays, with what was tried.
- **The Music inbox page** (in the menu, Ctrl K and Needs you) lists what's there under Needs you, Waiting and Filed, with Ignored folded away. It has **File it**, **File as this**, **Ignore**, **Undo**, **Look now** and, in Ask me, **File all sure**.
- **Careful with your files:**
  - it never deletes, overwrites or re-encodes, and never writes tags;
  - a whole album goes, or none of it, and across disks nothing moves, and it says so;
  - every file is noted before it moves, so a filing stopped part-way is put right at the next start;
  - History has every old and new path, and **Undo**, for 30 days, moves the files back if nothing has changed them;
  - an artist it adds follows nothing, so nothing else downloads, and the album is monitored only when the files complete it;
  - covers and notes stay in the inbox, and its line says so.
- **Found on disk** leaves the `_inbox` folder to it.
- **Not in it yet:** naming untagged files by their sound (AcoustID), and writing tags.

## New: Add all on Found on disk (#120)

- Each section of Found on disk (Films, Series, Music) has **Add all sure matches (N)**. One background job adds every sure row, one title at a time, each exactly as its own **Add** would: the files linked where they are, and nothing on disk written.
- **Films and series:** the rows whose TMDB match is sure (90 and over, as Automatic already uses).
- **Artist folders:** looked up on MusicBrainz as they're added, one request a second.
  - One artist of that name: added, following the section's choice (by default, the albums on disk).
  - None, several, or one already in the library: the folder stays listed with why, "▲ Not sure", and isn't looked up again at every scan.
- Album folders, Various Artists folders and anything not sure are left for their own Add.
- The confirm says how many it adds and how many it leaves (and, for music, roughly how long). While it runs, the section's line follows it ("◐ Adding 37 of 98 · …"). **Stop** ends it once the title in hand is added, never half an artist.
- **Automatic** now adds sure artist folders too (see the table above).

## RuTracker, hidden until checked (#94)

- **RuTracker is built in**, written from the structure of the forum software it runs on. It signs in with a username and password, or with the session cookie from your browser when the site asks for a captcha (StayArrwhile never answers a captcha). It sends one request every two seconds, and its "too many requests" page rests it.
- **It's hidden.** Nobody has checked it against the live site with an account yet, so it's listed only when `STAYARR_PREVIEW_INDEXERS=rutracker` is set. If you have an account and can try it, please say so on #94, which stays open until then.
- **For every site, from the work on it:**
  - a captcha shown in the answer to a sign-in now asks for the cookie, instead of "check the username and password";
  - a site that isn't UTF-8 (40 built-in definitions, 15 of them windows-1251) gets search words and sign-in fields in its own character set, so a Cyrillic artist's name finds something;
  - a site's "too many requests" page rests it at once, as a 429 does;
  - music names in RuTracker's shape ("(Rock) [CD] Artist - Album - 1990, FLAC (tracks+.cue), lossless", and Cyrillic names with their Latin spelling in brackets) are read right.

## New: images to pull, for amd64 and arm64

v0.4.5 is the first release published as images, on Docker Hub and GitHub's registry:

```
docker pull stayarrwhile/stayarrwhile:0.4.5
docker pull ghcr.io/stayarrwhile/stayarrwhile:0.4.5
```

- **`linux/amd64` and `linux/arm64`** (a Raspberry Pi 4 or 5, and other 64-bit ARM boards). Tags: `v0.4.5` and `0.4.5`, and `0.4` and `latest` once this release is published.
- **Built, tested and signed on GitHub's runners.** The signature is keyless (cosign): it names this repository's Images workflow, run on main or on a release tag. Each image carries its SBOM (CycloneDX) as a signed attestation. Build provenance isn't attached yet.
- **The Windows bundle comes in two zips.** `stayarrwhile-v0.4.5-windows-amd64.zip` downloads the image by its exact digest (from Docker Hub, else ghcr.io). `stayarrwhile-v0.4.5-windows-amd64-offline.zip` carries the image file, for a computer that can't reach either. Both name the same digest.
- **Anywhere else:** use the image in your `docker-compose.yml` in place of one you built, then `docker compose up -d`. Checking the download, below, shows how to check its signature.

## Other fixes

**Downloads**
- The first two grabs on a new install could fail. Each created the qBittorrent category, the second got "409 Conflict", and it waited 30 seconds to try again.
- The VPN guard no longer starts a download the size check is asking you about. One you keep while the VPN is down starts once it's back.
- A root folder below the free-space floor is now logged, once, while grabs for it are refused, and again when it's back above. System health, the log and the grabs read free space the same way.

**Searches**
- A pass over many albums (the upgrade search, an artist's Search missing, the release-day search, Search all wanted, RSS) waited 30 seconds for each album being moved, so moving a big artist stalled them for the whole move. A busy title is now left for the next pass, and its held releases are kept for it instead of being dropped.

**Imports**
- An answer on a held import's card now holds until the download is imported. Before:
  - **Replace without keeping the old file**, after **Import anyway**, brought the first card back, and the two took turns for ever;
  - the autopilot's retry, and an import queued again after a restart, brought answered cards back;
  - Import anyway also let the file past checks its card never named.

  Now each answer settles its own card's check and nothing else. A button pressed on a card that has changed since it was shown is refused, so Import anyway can never land on the recycle card and delete the old file for good.

**Music**
- An artist MusicBrainz no longer has (merged into another, or removed) failed its refresh every night, and its page didn't say why. Now its page says so and what to do (add the artist it was merged into, or remove this one), the nightly refresh leaves it alone, and its own **Refresh** asks again.

**The web pages**
- A change you ask for (Add, Approve, a grab, any change) now runs to its end even when the browser stops waiting, as when the page reloads straight after Add. Before, a request could be approved and its film never added.
- Ctrl K no longer flashes its commands while a search is on its way. It keeps the last results, or says "Searching…".
- In Select mode, a poster's badge moves below its checkbox, so "Wanted" no longer reads "nted".
- A job a worker started straight away could show as queued, and drop out of "Running now".

## Behind the scenes

Nothing here changes how StayArrwhile runs on your server. It changes how it's built and checked.

- **Built in the open.** The code has been public since 5 Dec. Every change goes through a pull request:
  - a quick check on GitHub's runners in minutes;
  - then the full one: the race suite in parts, the browser tests, the security checks, and the scripts under Windows PowerShell 5.1;
  - a merge queue that tests each change on top of main before it lands, so main stays green.

  Every change that moves files, or touches releases or security, had an independent review before it merged. The Nightly runs everything, the stress run included, on GitHub's runners.
- **The release is built and tested on GitHub's runners too:** the image, both Windows zips, a fresh install and an upgrade from v0.4.4's bundle, and the security checks. The release computer builds nothing: it checks what the runners made, checks it for personal details, and signs the checksums offline.
- **The images' supply chain:** base images and the tools' images pinned by digest and kept current by Dependabot; publishing stops unless main holds the tag's commit; only the organisation's admins can create a release tag.
- **Code scanning (CodeQL) on every change.** Its real findings were fixed in code: ids in the Radarr and Sonarr API are read at an int's own size, which is how a PUT with an unreadable id was found (see the table above). The rest were looked at one by one.
- **OpenSSF:** the Scorecard runs weekly, and the Best Practices badge is in the README. The repo also has a code of conduct and an accessibility statement.
- **Updates:** the SQLite driver 1.64.0, alass built with Rust 1.100, Trivy 0.77.0, ESLint 10, Storybook 11, Vite 8.4.1, and the web's other patch updates.
- **Tests that failed now and then were fixed at their cause.** Two were real races in the app (the VPN guard's resume, above, and a job's "queued" arriving after its "running"), one a real bug (a change lost when the page reloaded, above), and the rest the tests' own timing.
- **The release review.** Every release's new code is reviewed before it ships. Five read-only reviews (files and imports; downloads and indexers; decisions and the parser; security, the API and the web app; the release and CI) read everything since v0.4.4: 488 commits. They found 27 problems, and each was tried with a failing test or a step-by-step trace: **26 confirmed**, and 1 was not a bug.
  - By kind: 1 data loss, 8 unwanted downloads, 5 security (1 in the app, 4 in the release pipeline), 8 broken, 4 cosmetic.
  - 10 were already in v0.4.4, and 16 came with v0.4.5's own new code.
  - 25 are fixed here. The 26th leaves the Nightly's Docker Hub image stale after a re-run of a half-finished publish; it touches no installed copy, and its fix is planned for v0.4.6.
- **Since v0.4.4 shipped:** one serious bug was found in use (1337x's sizes, #184), and one fix came back (#5, finished here).
- **The release pipeline's own holes** (in v0.4.4 too; none reached an install):
  - a security scan that couldn't reach npm's registry read as clean, in CI, the Nightly and the release's security report;
  - a `v*` tag pushed on any commit would have published signed release images;
  - the repo's set-up script, run again, would have undone two protections on main and on the release tags;
  - the image's build pulled one part, the Dockerfile frontend, by tag rather than by digest.
- **Caught before release.** These came with v0.4.5's new code, and no installed version ever had them:
  - the household's search showed which films don't fit (see Security);
  - a download the size check refused, but whose client didn't remove it, was marked failed and searched again while it went on downloading. Now the removal is tried again at every check, and a card says so until the client lets it go (**Try again now**, **I'll remove it myself**);
  - the size check skipped a quality's size limit for a title with no runtime, or a name that gives its quality only by its file extension;
  - a file just past a size format's bound (10.3 GB under "over 10 GB", inside the 5% margin) was kept as fitting but scored as over, so the same release was grabbed again as an upgrade;
  - a file you keep was still replaced by the upgrade search and RSS when what it breaks is a format scored below zero;
  - a series added from Found on disk wasn't kept, as a film is;
  - a 2160p `.mkv` added from Found on disk that names no source counted as a known WEB-DL, so a true Bluray-1080p never replaced it;
  - the queue let a 2160p that names no source download beside a queued release whose source is known, and the import then turned one down: a whole download for nothing;
  - a word in a film's title ("The Proper Film") was still recorded as a proper at the import, so no copy of the same quality could replace the file;
  - an upscale named "RealESRGAN" wasn't read as one;
  - the Replace dialog, with **Allow one step down** on, could refuse its own pick, as two searches raced; a failed search lost the switch; and each episode now keeps its own search;
  - the "files don't fit" card had no link, though Settings said it had one, and sent episode files to Films;
  - a kept file offered Replace, which the server always refuses;
  - Settings · Autopilot counted its eight groups "of 7";
  - a documentation-only change at the top of main stopped the release command.

## Known issues

- **Replace works one title at a time.** Replacing many at once, and replacing by itself, come after v0.4.6's fixes. Until then, the Doesn't fit filter lists them, and each title's page has Replace.
- **A download's folder with a tag after its title isn't cleaned up** ("…-GRP[TGx]", common on 1337x), and neither is one with another name. Activity lists it under "Not looked at", to delete by hand, and the space stays used until you do. v0.4.6 takes a tagged folder as the download's own again, and lists any other for you to remove.
- **"Remove after import" leaves a one-file torrent's empty folder behind** when the client removes the torrent itself. Activity lists it, to remove by hand.
- **Sizes are shown in GB, but size rules count in GiB.** The pages show sizes as disks are sold (42.4 GB), while a size condition's "10 GB" is 10 × 1024³ bytes. So "Size: over 10 GB" starts at 10.7 GB as the pages show it, and some refusals print GiB as "GB". Doesn't fit's reasons already use the pages' units. One unit everywhere is planned.
- **Made-up sizes through Jackett or Prowlarr** ("512 MB" for every release) arrive as plain numbers in their feeds, so they can't be told from real sizes. Only StayArrwhile's own built-in definitions know a made-up size. The real-size check still stops such a download if your profile refuses it at its real size.
- **The feeds StayArrwhile serves** (Torznab, Newznab and the Prowlarr API) pass on a size the app itself treats as unknown as the number it read.
- **Built-in definitions that read an XML feed** (showRSS and 27 others) find nothing. This was so in v0.4.4 too.
- **A few names are read wrongly as upscales,** and so refused: some series whose own names hold "Upscale" or "4K", and a film called "A.I." with "Remastered" or "4K" after it. Grab one by hand from the release list. Upscalers it doesn't name yet (waifu2x, Anime4K, BSRGAN, Real-CUGAN) aren't read.
- **Propers and repacks:** a title word in an all-lowercase name ("undertow.s01e05.a.proper.send.off…") is still read as a proper, and so is a title that ends in the word ("Good and Proper"). A few tags written in Title Case ("Proper.Web-Dl", "Proper.Bluray.Dts") are no longer read as a proper, so such a proper isn't taken as an upgrade.
- **Not now on the "files don't fit" card** keeps only the files it named off the card, so a file found later brings the card back.
- **An answer from an old page:** Import anyway is offered on several kinds of held-import card. Pressed on a page opened before the card changed, or on a second device, it answers the card the download is held on now, if that card offers Import anyway too. Reload the page before answering a card that has been open a while.
- **A stuck download's Remove can do nothing** when the download's state changed between the card and the press: no removal, no search, and no word. The card stays, so press it again. This was so in v0.4.4 too.
- **Found on disk matches episode files by their numbers alone,** without checking the episode's title or air date. For anime, or a series numbered differently on TMDB than where its files were named, check its matches before adding.
- **An Add pressed just before the page reloads or closes can still be lost** by the browser before it's sent. The server side is fixed (see Other fixes).
- **Custom formats with a named language** still take a release that names no language to be in the title's original language, as in v0.4.4 and as Radarr's do.

## Upgrading

**On Windows,** double-click `install.cmd` from the new bundle, as before, from either zip. It asks nothing (unless your `docker-compose.yml` has lines of your own, as before). **Anywhere else,** pull the new image (above) and start it in place of the old one.

Either way, StayArrwhile backs itself up when it starts on an older database, before anything changes it (System's backups, "Before update"). The migrations then run by themselves:

- **00038:** the music inbox's albums.
- **00040:** files that don't fit their profile, with why. The check fills it at the first start.
- **00041:** the Upscaled and Interpolated formats in your film and series profiles (see the table above), the one-time notice that names them, and the library's files scored again at the first start.
- **00042:** the record of each Replace.
- **00043:** the marks for renaming renumbered episodes' files.

There is no 00037 or 00039: those numbers were never used.

**Settings to look at:**
- Needs you: the notice that names the profiles given Upscaled and Interpolated, and, once the check has run, the card that names the files that don't fit.
- Settings · Autopilot: **Sizes the indexer got wrong** is on Automatic, and **Files that don't fit** on Ask me.
- Settings · Files and naming: **Rename imported episodes** (when it's on, renumbered episodes' files are renamed too), and the **Music inbox**, Off.
- Behind a reverse proxy in a container of its own: list it in **Trusted proxies** (Settings · General · Security).

**Scripts** that use the Radarr or Sonarr API with an id that isn't a number get a 400 now. **Building it yourself,** or running the program outside the image: keep `indexer-definitions/` beside it, or set `STAYARR_INDEXER_DEFINITIONS`.

## Checking the download

`SHA256SUMS` lists every file that ships, and `SHA256SUMS.sigstore.json` is its signature:

```
cosign verify-blob --key cosign.pub --bundle stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt.sigstore.json --insecure-ignore-tlog=true stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt
sha256sum -c --ignore-missing stayarrwhile-v0.4.5-windows-amd64-SHA256SUMS.txt
```

The image's signature names this repository's Images workflow, run on main or on a release tag:

```
cosign verify docker.io/stayarrwhile/stayarrwhile:v0.4.5 \
  --certificate-identity-regexp '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The same with `cosign verify-attestation --type cyclonedx` checks its SBOM.
