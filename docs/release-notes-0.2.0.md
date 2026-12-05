# StayArrwhile v0.2.0 (pre-release)

v0.2.0 adds **Discover and requesting** (field notes F2) and puts the **Popcorn Galleon** into the app (F6).

**Why 0.2.0 and not 0.1.5:** Discover is a big new feature rather than a batch of fixes, so the owner chose a minor version.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

## New: Discover

A place for the whole household (owner, members and kids) to browse films and series without a title in mind, and ask for them in one click. It is the first item under Library in the sidebar, and the second tab on a phone.

- **At the top:**
  - The search that used to be the Ask page: type a title and ask for it, as before.
  - Tabs: All · Films · Series.
  - A **spotlight** of this week's trending titles that aren't in the library yet. It moves on every 7 s, like the banner on Films. It holds while you point at it or tab into it, has a Pause button, and stays still if your system asks for reduced motion.
- **Rows from TMDB:**
  - Trending this week
  - "Because you have …", from the two newest arrivals
  - Popular films and Popular series
  - In cinemas now, Coming soon, and New on digital
  - On TV this week
  - **Browse by genre**, then a few genre rows. A genre opens a full grid.
  - Rows load as you scroll to them. On a phone they swipe, with two and a half posters showing.
- **Every poster says what it is to the household,** as a symbol and a word:
  - ● **In library**
  - ◐ **62%** while it downloads
  - ◐ **Asked**
  - ◐ **On its way** (in the library, being searched for)
  - ○ **Not here**, or ○ **Out 12 Dec** when it isn't released yet
- **One button under each poster:**
  - **Play** in Plex or Jellyfin, or **Open** in the library
  - **Ask**
  - **Me too** when someone else already asked
  - **✓ Asked**, which cancels while the request is still pending
- **The detail:** click a poster.
  - It shows the backdrop, runtime, certificate, genres, the TMDB rating, cinema and digital dates, the overview and the cast.
  - For a series, it shows each season with what the library has. Ask for all of them, or for the seasons you pick. For a series already in the library, ask for the seasons it doesn't follow.
  - Once asked, it shows the request's four steps and what happens next, then "More like this".
  - The detail is part of the address, so Back closes it and a link to it can be shared.
  - On a phone it fills the screen, with the button in a bar at the bottom.

## Requesting, all in one flow

- **The same rules everywhere:**
  - Asking from Discover is the ordinary request, with the same quota, approval, "Me too" and notifications as before.
  - Ask's search, ⌘K and Discover now get each title's state from one place on the server, so a title reads the same everywhere.
- **Kids' accounts only see titles within their certificate limit,** in every row, in "Because you have …" and in the detail. Titles with no rating are hidden from them, as on Ask.
- **"Add" or "Ask":**
  - Accounts whose requests are approved at once (the owner, admins, and anyone set to auto-approve) see **Add**.
  - Everyone else sees **Ask**.
  - Both are requests, so they show under Requests.
- **The quota line** at the top of Discover says what's left, for example "3 films and 2 series left to ask for this week".
- **The phone's bottom tabs** are now Home, **Discover**, Requests and Coming up. Ask's search is at the top of Discover.
  - Old links still work: `/ask`, the Overview's "Ask for something" and the app shortcut open Discover with the search box ready.

## New: the Popcorn Galleon

The gauge logo makes way for the brand: a pirate galleon whose hull is a striped popcorn bucket.

- **The sidebar and other headers** show the ship pared down for small sizes.
- **The sign-in and first-run setup screens** show the full galleon beside the wordmark, and so does System · About.
- **The favicon, the Apple touch icon and the app icons** are the galleon. A new maskable icon lets a phone cut it to its own shape.
- **A phone that already has the app on its home screen:** Android picks up the new icon by itself after a while. iOS keeps the old one until you remove the app's icon and add it again.

## Under the hood

- **TMDB lists are cached on the server,** so Discover usually costs no TMDB requests:
  - trending for 1 hour
  - the other lists for 6 hours
  - recommendations for 24 hours
  - genres and cast for 7 days
  
  The usual TMDB limit of 20 requests a second still applies.
- **What TMDB sees:** Discover asks TMDB for its public lists, with your language and certification country. "Because you have …" asks for recommendations for your two newest arrivals by their TMDB number. TMDB already sees every title StayArrwhile looks up.
- **New API:** `GET /api/v1/discover`, `/discover/rows/{row}` and `/discover/titles/{kind}/{tmdbId}`, for any signed-in account.
  - Search results (`AskResult`) gain `state` and `progress`.
  - A request's source can be `discover`.

## Upgrading from v0.1.4

- **With the Windows bundle:** run the new bundle's `install.cmd`, as for v0.1.4. The compose file is unchanged, so your `.env`, including the downloads folder and the share's names, is kept.
- **The database:** v0.2.0 adds no migration. A "Before v0.2.0" backup is taken first, as on every version change.
- **TMDB:** Discover uses the TMDB key you already set. Without one, Discover says so: the owner is told where to add it, and members are told to ask the owner.
- **The household:** the phone tab that said **Ask** now says **Discover**, and bookmarks to `/ask` still work.

## Known limits

- **The real TMDB:** Discover was tested against a fake that answers with TMDB's own fields. With the owner's OK, one read-only check against the real TMDB passed on 23 Nov (`TestLiveTMDBDiscover`, 15 requests). Every list, genre, cast and recommendation answer had the fields the fake has. No request was created.
- **A kids' account's first visit** to a row can take a few seconds. Each title's certificate is looked up on TMDB once and then cached (films for 12 hours, series for 6 hours).
- **Play** in Discover was tested against the fake Plex and Jellyfin, not against a real Plex server.
- **The installer:** the upgrade from v0.1.4 was tested on the build PC with `-LocalMediaForTest`, not on the owner's PC.
- **Not in this release:** a more cinematic Overview (F3), automatic updates (F4) and the marketing README (F5).
