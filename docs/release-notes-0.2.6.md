# StayArrwhile v0.2.6 (pre-release)

v0.2.6 is a set of **quick, visible fixes** the owner asked for on 25 Nov: Play no longer looks like Add, the stat tiles fit a phone, every sidebar entry has an icon, and some housekeeping. These are field notes items 53, 54, 55 and 57. Nothing about searching, grabbing or importing changed.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.2.5](release-notes-0.2.5.md), [v0.2.4](release-notes-0.2.4.md), [v0.2.3](release-notes-0.2.3.md), [v0.2.2](release-notes-0.2.2.md), [v0.2.1](release-notes-0.2.1.md), [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

## Changed: Play is cream, Add is brass

- **Before:** "Play on Plex" and "Add" were both brass buttons, so "watch it" and "get it" looked the same, on Discover above all.
- **Now:** Play on Plex and Play on Jellyfin are a **cream** button with dark text and the ▶ mark, everywhere they appear: Discover's rows, genre grids, spotlight and detail; the Films and Series banners; the Overview's hero and arrivals; the film and series pages. That's the cinema convention for Play.
- **Not changed:** Add and Ask stay brass. Asked and Me too stay outlined. Open stays a plain outlined button.
- **Every accent:** cream is never an accent colour, so Play stays different from Add whether the accent is house brass, teal, signal or mint (Settings · General). Hover is a lighter cream and pressing a darker one, and the text stays at better than 4.5:1 on all three. The focus ring is the usual 2 px accent ring.
- Music has no Play button: Plex and Jellyfin links are for films and series only, as before.

## Fixed: stat tiles fit a phone, with no grey block

- **Before:** on a phone (360 to 430 px wide) the Films tiles (Titles, Wanted, Arriving, Upcoming) wrapped three and one, and the space beside the last tile showed as an empty grey block. The Series tiles did the same, and the info strips on a film's or series' page, Activity's pipeline and System's About and dials could leave grey filler cells at the end of a row.
- **Now:** the Films and Series tiles are **two by two** on a phone and one row on a computer. The Forecast's three tiles are two plus one across the whole width. On the info strips, the last cells in a row grow to fill it, so there is never an empty cell, at any width.
- Music and Indexers had no such tiles to fix: Music's header has only "Add an artist", and the Indexers instruments are one column on a phone.

## New: an icon for every sidebar entry

- **Before:** only Discover, Overview, Forecast and Requests had icons. Films, Series, Music, Activity, Indexers, Profiles, Settings and System had a small dot, and Activity's brass dot looked like a status.
- **Now:** every entry has its own icon, in the same "Clean classic" line as the others, and the current page's is brass:

  | Entry | Icon |
  |---|---|
  | Films | a film frame |
  | Series | a TV |
  | Music | two notes |
  | Activity | a pulse line |
  | Indexers | a radar |
  | Profiles | sliders |
  | Settings | a gear |
  | System | a server |

- **Statuses moved to the right,** next to the counts, as small badges with a symbol and a word: Activity "● 3" (a screen reader says "3 in progress"), Requests "● 2" ("2 waiting"), Indexers "▲ 1 down" in place of "2/3" when one is failing ("2 of 3 online, 1 down"), and System "▲ 2" ("2 issues"). Plain counts are spoken with their word too ("412 films").
- **The same icons are used** in the phone menu, in ⌘K's "Go to" results, and beside the page title on each section's page.

## Housekeeping

- The web code is now all Prettier-formatted, and `make lint` (so CI too) checks it.
- Two browser tests set up their own quality profile instead of depending on another test's 10,000-film demo data, so they pass in any order. One of them now also runs when the README screenshots are taken.
- New browser checks: Play and Add have different fills on Discover at phone and desktop widths, under all four accents; the tiles and info strips leave no empty cell at 360, 390, 430 and 1440 px; every sidebar entry has an icon.
- The README screenshots were taken again, so they show the new buttons and icons.

## Upgrading

- No database change (the schema stays 14). Upgrade with the bundle's `install.cmd`, as before.
- Nothing to set: the new look applies straight away.
