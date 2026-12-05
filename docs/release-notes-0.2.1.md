# StayArrwhile v0.2.1 (pre-release)

v0.2.1 makes automatic grabs skip **poorly seeded torrents**. Each quality profile now has a **minimum seeders**, and there is a set of **default film and TV profiles** that use it. The minimum set on each indexer now applies too (field notes items 23 and 24). And the owner chooses which pages each household account can open (F7): by default, members see **Discover** and **Requests** and land on Discover.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

## Page access per user (F7)

- **Members and kids accounts**, the ones you already have included, see only **Discover** and **Requests**, and land on **Discover** when they sign in. The owner and admins see every page and land on the Overview, as before.
- **Per person:** Settings · Users · *a person* · **Pages** has a switch for each of Discover, Requests, Overview, Films, Series, Music and Forecast, and **Lands on**, which can be any page they're allowed.
- **The app shows only what they may open:** the sidebar, the phone tabs and ⌘K. A link to any other page takes them to their landing page, with no error. Someone who lands elsewhere still opens the Overview, if allowed, at `/overview`.
- **It's enforced on the server, not just hidden:** the APIs behind a closed page answer "Not available to your account" (403). Asking from Discover works with Discover or Requests; the list of requests and approving need Requests.
- **Kids accounts** keep their certification limit on every page they can open.

## Minimum seeders

- **On each quality profile:** Profiles · *a profile* · **Minimum seeders**. The cards show it as, for example, "20+ seeders".
- **The highest of three applies:** the profile's, the indexer's (Indexers · *an indexer* · Minimum seeders) and Media management's. A torrent with fewer seeders is not grabbed automatically. 0 on a profile means "only the other two".
- **Every automatic grab uses it:** Discover's Add and Ask, ⌘K, watchlists, the RSS sync, and the missing, upgrade and cutoff searches. Films, series and music alike.
- **Usenet is exempt**, since Usenet has no seeders.
- **A manual search** still lists those releases, with the reason in plain words ("Only 3 seeders; profile HD-1080p needs at least 20"). **Override** still grabs one.
- **Discover says why** a title you added hasn't arrived yet, for example "Nothing grabbed yet: needs 20+ seeders · the best had 3". Only the owner and admins see it, since the reason can name an indexer or a profile. The missing search tries again on its schedule, so a release that gains seeders is picked up later.
- **Fixed (item 23):** the minimum seeders set on an indexer (or imported from Prowlarr or Radarr) used to be ignored.

## Default profiles

These cover the usual cases. Preferences go through ordinary custom formats with TRaSH-guide names (**x265 (HD)**, **HDR**, **DV**, **Size: over 10 GB**), so you can see and change every score in the Profiles editor.

| Profile | For | Qualities | Cutoff | Prefers | Min seeders |
|---|---|---|---|---|---|
| **HD-1080p** | Films (default) | WEB 1080p, Blu-ray 1080p | Blu-ray 1080p | | 20 |
| **HD Space Saver** | Films | 720p and 1080p WEB and Blu-ray, nothing over 10 GB | WEB 1080p | x265 | 20 |
| **UHD-2160p** | Films | WEB 2160p, Blu-ray 2160p | Blu-ray 2160p | HDR, then Dolby Vision | 20 |
| **Best Quality** | Films | Remux 1080p, Blu-ray 2160p, Remux 2160p | Remux 2160p | HDR, then Dolby Vision | 20 |
| **Any** | Rare and old films | SD to 4K | Blu-ray 1080p | | 5 |
| **TV HD-1080p** | Series (default) | WEB 1080p (no Blu-ray re-grabs) | WEB 1080p | | 20 |
| **TV Space Saver** | Series | WEB 720p and 1080p | WEB 1080p | x265 | 20 |
| **TV UHD-2160p** | Series | WEB 2160p | WEB 2160p | HDR | 20 |
| **Anime 1080p** | Anime | HDTV, WEB and Blu-ray 1080p | Blu-ray 1080p | | 10 |

- **Anime 1080p** allows HDTV-1080p because fansub groups such as SubsPlease name no source, so their releases read as HDTV, as in the TRaSH guides' anime profile. Set the series type to **Anime** (Edit series) for absolute numbering; that is a series setting, not a profile one.
- **Music profiles** keep no minimum of their own (Media management's, 1 by default, still applies): public music torrents are thin. Set one on a music profile if you want it.

## Choosing the defaults

- **Profiles · Defaults** picks what new films and new series get when nothing else names a profile: Discover, ⌘K, watchlists, and an add whose root folder has no default profile.
- **A new install** uses **HD-1080p** for films and **TV HD-1080p** for series.
- **An upgraded install keeps what it used before**: the first film or series profile by name (for an account with no allowed profiles of its own). With the factory profiles that is usually **Any**, SD to 4K with no minimum of its own, which is the likely reason Discover's Add grabbed 0-seed torrents.
- **Household accounts** ask with their own profiles (Users · *a person* · **Allowed profiles**). When an account may use the default for the kind, its film asks use the film default and its series asks the series default. A new member gets both defaults; a kids account gets a profile called "Kids" when there is one, otherwise the defaults too.

## Upgrading from v0.2.0

- **With the Windows bundle:** run the new bundle's `install.cmd`, as for v0.2.0. The compose file is unchanged, so your `.env` is kept.
- **The database:** two migrations. 00012 adds the profile's minimum seeders (0 on every existing profile) and a note of why the last search grabbed nothing. 00013 adds each account's pages and landing page. A "Before v0.2.1" backup is taken first, as on every version change.
- **Your household's pages:** members and kids accounts you already have get the new defaults too: Discover and Requests, landing on Discover. To give someone more, switch the pages on for them under Settings · Users · *a person* · **Pages**.
- **Your profiles are not changed or removed.** On first start v0.2.1 adds the default profiles you don't have yet, matched by name, once. If you delete one later, it stays deleted. Formats you already have with the same names (for example a TRaSH "HDR") are used, not replaced.
- **One exception:** the factory **HD-1080p** gets a minimum of 20 seeders, but only if it still has its factory settings. If you changed it in any way, or the *arr import replaced it with your Radarr profile of the same name, it is left as it is.
- **Then, to get the 20+ seeders on Discover's Add:**
  1. Open **Profiles** and, under **Defaults**, set **New films get** to **HD-1080p** (or another profile) and **New series get** to **TV HD-1080p**. The list shows each profile's minimum ("HD-1080p · 20+ seeders"). If HD-1080p shows none (you changed it, or the import replaced it), open it and set **Minimum seeders** to 20.
  2. If you'd rather keep your imported profiles (such as "HD - 720p/1080p (Films)"), open each one and set its **Minimum seeders** instead.
  3. Titles already in the library keep their profile. Change one on its page (Edit) where you want a new profile; there is no bulk change yet.
  4. Household members keep the profiles they were allowed (usually Any). To give their Discover asks the 20+ seeders, switch on **HD-1080p** and **TV HD-1080p** in each one's **Allowed profiles** under **Users**.
- **Notice:** if you use Recyclarr on a new install, the default formats share TRaSH names. Delete them first, or tell Recyclarr to replace formats it finds by name.

## Under the hood

- **API:**
  - A user has `pages` and `landingPage` (Me, the user and its PATCH). The APIs behind a closed page answer 403.
  - `Profile.minSeeders` (0 to 1000).
  - `GET` and `PUT /api/v1/profiles/defaults`.
  - A release decision has `minSeeders` (what it needed); a Discover result has `searchNote`.
- The Radarr and Sonarr compat APIs don't carry the profile's minimum. Saving a profile through them (Recyclarr, say) keeps it, and so does the *arr import when it replaces an unused default profile of the same name.

## Known limits

- **Field notes item 22** (an artist looks finished while MusicBrainz retries) is still open.
- **The series note** in Discover is the last automatic search's reason for the whole series; one season can be waiting while another was grabbed.
- **The installer:** the upgrade from v0.2.0 was tested on the build PC with `-LocalMediaForTest`, not on the owner's PC.
