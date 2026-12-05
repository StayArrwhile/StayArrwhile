# StayArrwhile v0.3.0 (pre-release)

v0.3.0 is the first part of **the new look** you approved on 26 Nov (field notes F25, `design/f25/`): a new frame for the whole app, Home for everyone, and Discover and the library as rows of posters. It is the first of three parts. v0.3.2 brings the film and series pages and "Add with…"; v0.3.3 brings your Home, Activity, Requests and the admin pages. (v0.3.1, in between, is a set of back-end fixes with no change to the look.)

**Nothing about searching, grabbing, importing or renaming changed.** This release is the interface, plus three small answers from the server to feed it.

It is still a pre-release for testing on your own setup, not 1.0. The [v0.2.6](release-notes-0.2.6.md) and earlier notes still apply in full.

## Read this first: what moved where

Every old address still works. Bookmarks, notification links and the installed app's start page all land where they did.

| You used to… | Now |
|---|---|
| Use the **sidebar** on the left | It is gone. The pages everyone uses are in a **bar across the top**: Home, Discover, Films, Series, Music, Coming up. |
| Open **Overview** | It is called **Home**, first in the bar, at the same address (`/`). Your Home is the same page as before; it is re-ordered in v0.3.3. |
| Open **Forecast** | It is called **Coming up**, at the same address (`/forecast`). Storm warnings are still storm warnings. |
| Open **Activity**, **Requests**, **Indexers**, **Profiles**, **Settings** or **System** from the sidebar | Press **The bridge** (the ship's wheel, top right). The bridge is the admin side: it has its own list down the left. Only you and admins see it. |
| Switch between settings pages with the **row of tabs** | Use the bridge's list: Connections, Profiles, Files and naming, Notifications, People, General. |
| Open **Settings · Media management** | The bridge · **Files and naming** (same page, same address). |
| Open **Settings · Users** | The bridge · **People** (same page, same address). |
| Open **Settings · Indexers** | The bridge · Indexers, then **Indexer settings** at the top of the page. |
| Read the **clock, RSS and MB/s** at the top | Press the **status chip** in the bar ("◐ 4 at sea · ▲ 3 need you"). It opens a short list: what is downloading and how fast, what needs you, the time and the next RSS run. |
| Turn on **Viewer mode** on the Overview | It is **View as the household**, in the same place on Home. It now shows exactly what the household sees. |
| Search from **Discover's own search box** | Use **Search** in the bar, or Ctrl K. It is the same search everywhere, and it asks for titles too. |
| Press **Add**, **Ask** or **Play** under a Discover poster | Rest the pointer on the poster (or tab to it): a card opens with the button. On a phone, tap the poster. |
| See the **Films grid** when you open Films | Films opens in **Rows**. Press **Grid** or **Table** for the A to Z views; your choice is remembered. |
| Find **status, profile, quality and genre** filters above the grid | Press **Filters**. Sort and the title box are still on the page. |
| On a phone: open the **menu in the corner** | It is gone. There are five tabs: Home, Discover, Library, Activity, More. **More** lists everything else. |
| On a phone: find **Films** and **Series** in the menu | The **Library** tab, with Films, Series and Music across its top. It remembers the last one. |

To find the bridge without knowing its name, search for "settings", "manage" or "admin".

## New: a top bar, and the bridge

- **Before:** a 232 px sidebar listed twelve places on every page and took a strip off every backdrop.
- **Now:** a bar across the top with the places everyone goes, one Search button, the status chip, The bridge and your account. Artwork runs edge to edge under it. Over a hero the bar is clear; once you scroll it turns to dark glass; on other pages it is solid.
- **The bridge** is the admin side behind one door: **Now** (Activity, Requests), **Set up** (Indexers, Connections, Profiles, Files and naming, Notifications, People, General) and **Health** (System). Each entry has its icon. Where something needs saying, it says it in words: "◐ 4 at sea", "▲ 1 waiting", "▲ 1 down", "▲ 2 checks".
- **The pages on the bridge are the same pages as before.** Only the frame around them changed. They get their own new look in v0.3.3.
- **The bar shows each person only what they may open.** A household member sees their own pages and no bridge.

![Home before and after, on a computer](brand/release/0.3.0/home-1440.webp)

## New: everyone lands on Home

- **Before:** you landed on the Overview and the household landed on Discover.
- **Now:** everyone lands on **Home**.
  - **Yours** is the Overview you know, renamed.
  - **The household's** is their own: the newest thing they can watch, with Play; **Ready for you** (what they asked for that has arrived, then the latest arrivals); **Your requests**, each saying where it stands; **New in the library** if they can open Films or Series; then Discover's first rows.
- A child's Home only shows titles inside their limit.
- **What the household no longer sees:** the harbour board and "This week". Those are yours. Nothing of your Home is sent to a member's browser at all: the server builds their Home separately.

### What happens to existing accounts at this upgrade

- **Once, when this version installs,** every member and kids account gets Home added to their pages, and Home becomes the page they open on. They keep every page they had.
- If someone opened on Discover before, they now open on Home. Discover is still one press away.
- **You can still choose another opening page for one person** in The bridge · People. What you set after this upgrade stays, through restarts and later upgrades. The switch does not run again.
- An account with no pages at all still opens on its account page.

![A household member's first page before and after](brand/release/0.3.0/member-landing-1440.webp)

## Changed: Discover

- **Before:** a big "DISCOVER", a search box, tabs, a tall spotlight, then rows where every poster had a button under it. On a 1440 px screen you scrolled to see a whole row.
- **Now:**
  - A shorter spotlight, then **All · Films · Series**, then rows. A full row of posters is on screen without scrolling.
  - **No button under each poster.** The corner badge says where a title stands, with a symbol and a word: ● In library, ◐ At sea, ○ Asked (waiting for your yes), ◐ Asked (approved), ◐ On its way, ○ Not here, ○ Out 26 Nov.
  - **Rest the pointer on a poster** for a third of a second and it lifts and opens a card with the facts and the one thing you can do: Add, Ask, Me too, Play or Open, plus Details (Open stands alone: it is the same door). Sweeping along a row sets nothing off. With the keyboard, the card opens as soon as a poster has focus; Down moves into it and Escape closes it.
  - **On a phone, tap a poster** and the same card comes up from the bottom.
  - **Studios and networks:** a new row of plain name tiles for the studios and networks you have most of ("9 films here"). A tile opens that studio's or network's titles.
  - **A title opens over the row.** It has its own address (`/discover/title/film/123`), so you can link it or reload it. Back, Escape and the close button all return you to the same row, at the same place, with the same poster selected. What the title shows is unchanged until v0.3.2.
- **Keyboard:** each row is one stop. Left and Right move along it, Home and End jump to its ends, Tab moves to the next row.

![Discover before and after, on a computer](brand/release/0.3.0/discover-1440.webp)

## Changed: Films, Series and Music

- **Before:** a tall banner, four stat tiles, seven filter controls, then the whole library A to Z.
- **Now:**
  - **Rows first.** *Just docked*, *At sea and wanted*, *Recently upgraded* and your top genres. Series adds *Next episodes* as wide pictures, one a series. Music uses square covers, with rows of artists by genre. Each row holds 20 at most; "See all" opens the full list.
  - **One sentence in place of the tiles:** "416 films. 4 are wanted, 1 is at sea and 2 aren't out yet."
  - **The banner is shorter,** so the first row shows under it. On a phone there is no banner: the page opens on the rows.
  - **Rows · Grid · Table** (Series and Music: Rows · Grid). Grid and Table are the views you had, with every filter, sort and bulk action. Your choice is remembered; opening a filtered link doesn't change it.
  - **Filters** opens a sheet with Status, Profile, Quality and Genre, on a computer as well as a phone. Filters that are on show as chips you can remove.
- **Not in this release:** a Collections row. No film stores its collection yet; that comes with v0.3.2.
- **Unchanged:** a film's, a series' and an artist's own page. Those are v0.3.2 (and the artist page v0.3.3).

![Films before and after, on a computer](brand/release/0.3.0/films-1440.webp)

## On a phone

- **Before:** four tabs, and everything else in a menu in the top corner.
- **Now:**
  - **You:** Home, Discover, Library, Activity, More.
  - **The household:** Home, then Discover, Library, Requests and Coming up, by what you allow each person. That is five at most, so they never need More. A new member has Home, Discover and Requests.
  - **Library** is one tab with Films, Series and Music across its top.
  - **More** is a sheet from the bottom: Requests, Coming up, the bridge's pages, your account and Sign out.
  - The top bar is the page's name, Search and your initial. Search opens full-screen.

![Home and Discover on a phone, before and after](brand/release/0.3.0/phone-390.webp)

## The look

Everything that makes it yours stays: the dark sea palette, brass, the galleon, the sea words, storm warnings, and a symbol and a word for every status.

On the pages that moved:

- **Calmer type.** One wide, capital title a page. Headings are in sentence case. The code font is kept for what a machine wrote: paths, file names, live numbers.
- **Softer corners:** 6 px on buttons, 8 on posters and cards, 14 on sheets. Status pills keep their square shoulders.
- **Brass means "do this", cream means "watch this".** One brass button a view.
- **Words on a picture always sit on a dark scrim.** It is checked against pure white artwork, so a bright backdrop can't wash them out.

## Motion

Four movements, one set of timings:

1. **Poster to page:** the poster you press moves to its place in the title, and back.
2. **A slow drift** on the hero's backdrop. It holds still while you point at it.
3. **A lift** and a brass ring on the poster you point at or tab to.
4. **Loading shapes** where rows and heroes will appear.

All four stop under your system's reduced-motion setting and with **The bridge · General · Animate** switched off. A browser without the moving-poster effect simply cuts.

## How fast

Time until the first poster is on screen on Films, with the 10,000-film test library (the middle of ten warm loads, same machine):

| | v0.2.6 | v0.3.0 |
|---|---|---|
| Films, first poster | 125 ms | 120 ms |

The rows page asks the server once for all its rows, each capped at 20, so it does not slow down as the library grows.

## For the record

- **Accessibility:** the contrast and keyboard checks run on every new screen at 1440 and 390 px. The phone checks from v0.2.4 (no sideways scroll, no overlapping controls, 44 px targets) cover the new routes, as you and as a member.
- **Old addresses:** a test opens every one of them and checks where it lands, including `?title=` links, `/ask` and the old settings addresses.
- **New addresses:** `/discover/title/film/<id>` and `/discover/title/series/<id>`, `/discover/studio/<id>`, `/discover/network/<id>`, `/library` (the phone's Library tab) and `/bridge`.
- **Privacy:** nothing new leaves the box. Studios and networks reuse title details already fetched from TMDB.
- The README screenshots were taken again.

## Upgrading

- **One database change** (the schema goes from 14 to 15): the one-time switch to Home described above. A backup is taken before the upgrade, as always.
- Upgrade with the bundle's `install.cmd`, as before.
- **An installed app on a phone** picks up the new frame the next time it is opened with the server reachable.
- **Nothing to set.** If you would rather someone opened on Discover, change it in The bridge · People.

## Left for v0.3.2

- The film and series pages (F24) and "Add with…" (item 56), including the split Add button and trailers.
- The Collections row and the collection banner.
- A title opened from a library row opening over the row, like Discover's.
