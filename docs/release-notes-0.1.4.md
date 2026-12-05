# StayArrwhile v0.1.4 (pre-release)

v0.1.4 is the second batch of fixes from the owner's real-world testing. It covers items 15 to 21 in the project's planning notes. It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

Not in this release: the features in the field notes, such as F2 (a Discover page), F3 (a more cinematic Overview) and F6 (the new logo in the app). They stay under Features.

## Fixed: music downloads (item 15)

- **Release names with HTML codes now parse.** The Pirate Bay's definition reads apibay's JSON API, which sends names like `Sabrina Carpenter &ndash; Man&rsquo;s Best Friend Pop (2025) 320_kbps Beats⭐`.
  - **Before:** nothing decoded those codes, so the music parser couldn't find the "Artist – Album" split. Every such release was "✕ Rejected — Couldn't read an artist and album from this release name".
  - **Now:** every indexer's release titles are decoded once, in one place, whatever the response type: JSON, HTML or a Torznab feed that escapes twice. Before parsing, the parser also decodes any code that is left and turns typographic dashes, quotes and spaces (– — ’ “ ”) into plain ones. The release keeps its original name.
  - **This helps films and series too,** wherever a title had a code: `Harbour&rsquo;s Edge`, `Glass &amp; Iron`.
- **A genre word after the album is forgiven.** Some uploaders add the genre, as in "Man's Best Friend **Pop** (2025)". One known genre word at the end of the album name no longer stops the match. An album whose real title ends in that word, "Pure Pop", still matches exactly.

## Fixed: library screens

- **Edit an artist (item 16).** The artist page has an **Edit** button, and "Profile · Lossless" opens the same dialog. It covers:
  - monitored
  - the quality profile
  - the metadata profile
  - whether new albums are monitored
  - **Allow discography packs**, which could never be switched on before
  - remove from library (files stay on disk)
- **Search wanted titles from the list (item 17).**
  - **Films:** each wanted card and row has **Search**. The Wanted view has **Search all wanted (N)**, which searches exactly the films shown, filters included. Progress shows in System · Running now, and grabs in Activity. The indexers' own limits apply.
  - **Series:** the same, with **Search all missing episodes (N series)**.
  - **Detail column:** it says "searched 11 h ago · next search in 4 h" instead of "searching" when nothing was running.
  - **Profile column:** long names stay on one line, with the full name on hover.
- **Missing albums lists the albums (item 18).** Music's "Missing albums" now shows the albums themselves. Each has its cover, artist, year, the edition it wants and its state, with **Search** and **Manual search**, and there is **Search all missing (N)**. Manual search opens the album with its search already running.
  - The artist badge says "▲ 1 OF 7 ON DISK". Before, "1 OF 7 ALBUMS" read as "1 missing".
- **Sort by clicking a column heading (item 19).**
  - **How it works:** click a heading to sort by it, and click again to reverse. The sorted column shows ▲ or ▼, and screen readers hear "sorted ascending" or "sorted descending".
  - **Remembered:** the sort is part of the address, so it survives a reload, and the Sort menu always agrees with the headings.
  - **Films** sorts on the server, by Title, Year, Status, Quality, Size or Profile. The Sort menu gained Status, Quality and Profile.
  - **Also sortable:** Activity's history, Requests, Users, Indexers and the Cardigann definitions.
  - **Series and Music** have no table view, so they have no headings. Series keeps its Sort menu in the address.

## Fixed: settings

- **Root folders (item 20).**
  - **Removal is guarded:** a root folder can't be removed while any film, series or artist lives in it. The message says how many, for example "This root folder still holds 1 series." Before, only films were checked, so a TV or Music root could be removed from under its series and albums.
  - **Counts and sizes:** TV and Music roots now show their series and artists and the space their files use, instead of "0 series · 0 B".
  - **Default profile:** every root folder can have one. A Music root lists the music profiles.
- **Media server libraries (item 21).**
  - **New libraries appear by themselves:** the libraries are read again with each health check, every 5 minutes by default. A library added in Plex later, such as a new Music library, appears without pressing Test. The automatic re-read only adds and updates, so a server that answers with no libraries for a moment never loses a mapping. A library deleted in Plex goes when you press Test.
  - **Suggestions match folders:** a new library is suggested a root folder only when its folder matches one. Plex's Windows paths (`M:\Media\Movies`, `\\nas\share\Media\Movies`) are first translated through the share's names that the installer recorded in v0.1.3. Before, a library could go to the only root folder of its kind, whatever its folder was.
  - **Crossed mappings are flagged:** if a library's folder clearly belongs to another root folder, the Connections card says so, for example "Its folder M:\Media\Movies looks like /media/Movies, not /media/TV". System · Health warns too. A library that isn't mapped says "○ Not mapped", with a prompt.

## Upgrading from v0.1.3

- **With the Windows bundle:** run the new bundle's `install.cmd`, as for v0.1.3. The compose file is the same as v0.1.3's, so your `.env`, including the downloads folder and the share's names, is kept as it is.
- **The database:** v0.1.4 adds no migration. A "Before v0.1.4" backup is taken first, as on every version change.
- **Your mappings and settings stay as they are:**
  - the three remote path mappings
  - the recycle bin `/media/_recycle`
  - the library mappings you made
- **After the upgrade:**
  - **Media server mappings:** the Connections card shows a warning on any library that looks crossed. Nothing is changed for you.
  - **Plex traffic:** the health checks now read each media server's library list. That is a few small requests to Plex every 5 minutes.
  - **Root folders:** removing one is refused while anything lives in it. Move or remove those titles first.

## Known limits

- **Plex:** the library re-read, the folder translation and the mismatch warning were tested against the fake Plex with Windows-style paths, not against a real Plex server.
- **The Pirate Bay:** the decoding was tested with the owner's real release name in a JSON fixture of the apibay shape, not against the live site.
- **The installer:** the upgrade from v0.1.3 was tested on the build PC with `-LocalMediaForTest`, not on the owner's PC.
- **Not in this release:** Discover (F2), a more cinematic Overview (F3) and the new logo in the app (F6), all planned for later.
