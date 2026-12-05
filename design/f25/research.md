# F25 · Pattern study: Apple TV, Netflix, Disney+ and Seerr

Written 26 Nov 2026 for field notes F25. It records **patterns only**. Nothing here copies another product's branding, artwork, wording or exact layout, and the build must not either.

**How to read it.** Each section describes a pattern, says how sure we are of it, and ends with **Borrow**: what StayArrwhile takes and for which screen. The proposal (`proposal/index.html`) draws the result.

**How sure.** Three levels are used:
- **Sourced:** stated in a public source listed at the end.
- **Code:** read in Seerr's open-source repository (develop branch, 26 Nov 2026).
- **Common knowledge:** long-standing behaviour of the product that the searches did not turn up a citable page for. These are marked, and the build should not lean on their details.

## 1. Navigation

| Product | Pattern | How sure |
|---|---|---|
| Apple TV | Very little chrome. Content starts at the top edge, and navigation floats over it as translucent glass. The 2025 redesign moved to portrait poster art and fits more titles on screen. Reviewers called it polish, not an overhaul. | Sourced (Apple newsroom, 9to5Mac, PCWorld, AppleInsider) |
| Netflix | A slim bar of a few destinations and search over a hero. The 2025 TV redesign moved shortcuts to the top where they are easier to see, and showed fewer, larger titles. | Sourced (Netflix Tudum, Engadget) |
| Disney+ | A top bar of a few tabs on TVs, with a vertical menu for the rest. Brand tiles sit high on Home as a second way in. | Sourced (Disney+, Tom's Guide, Engadget) |
| Seerr | A 256 px sidebar from 1024 px: Discover, Movies, Series, Requests (with a count), then admin items. Below that it is a drawer. The top bar is fixed, clear at the top of the page and frosted once you scroll 20 px, and holds search and the account menu. On a phone, a bottom bar shows four items and a "more" button that slides a panel up with the rest. | Code (`Layout`, `Sidebar`, `MobileMenu`) |

**What they agree on:** the people who watch get four or five destinations, search is always one tap away, and the bar gets out of the artwork's way. Only Seerr, the one with an admin side, keeps a sidebar, and it is the weakest part of its look.

**Borrow:**
- **Shell (v0.3.0):** a top bar that is clear over a hero and turns to glass on scroll (Seerr's 20 px rule, Apple's glass). Five destinations for everyone: Home, Discover, Films, Series, Music, with Requests and Coming up beside them for the household.
- **The admin side** keeps a side list, because twelve destinations don't fit a bar. It sits behind one door, **The bridge** (the owner's name for it, 26 Nov), which only owners and admins see, and it replaces both today's System group and the seven settings tabs. A narrow icon rail on every page is the alternative. See the proposal's decision 1.
- **Phone:** four tabs plus **More** (Seerr's pattern), so the owner reaches Activity and Settings without the drawer. Today the owner's phone has no route to Films, Series or Activity except the hamburger.

## 2. Home and browse rows

| Product | Pattern | How sure |
|---|---|---|
| Netflix | The home page is a stack of titled rows, each a reason to look ("because you watched…", top ten, new). Cards carry a short badge ("New season"). | Sourced (Tudum user guide) |
| Disney+ | A hero carousel, then a brand row, then themed rows. Badges such as "New series" and "Season finale" on tiles. Portrait posters since the 2025 redesign. | Sourced (Disney+, Tom's Guide) |
| Apple TV | A large hero, an "up next" row first, then editorial rows of mixed card shapes (portrait posters, wide stills). | Sourced for posters and density; row order is common knowledge |
| Seerr | Discover is a list of "sliders": recently added, recent requests, watchlist, trending, popular, genres, upcoming, studios, networks. Admins can reorder, switch off and add their own. | Code (`Discover`, `constants.ts`) |

**Borrow:**
- **Library home (v0.3.0):** Films and Series open as rows, not a grid of 416: "Just docked", "At sea now", "Wanted", "Recently upgraded", "By genre", then **See all** to today's virtual grid and table, which stay for sorting and bulk work.
- **Row order is by what needs a decision first,** not by what is popular: for the owner, "Needs you" outranks everything; for the household, "Ready to watch" does.
- **Badges on cards** in one corner only, always a symbol and a word (the house rule already).
- **Wide stills for "continue" rows** (next episode of a series you have) and portrait posters elsewhere: two card shapes, as Apple TV mixes them.
- **Studio, network and collection tiles** as a row on Discover (Disney+'s brand row, Seerr's studios and networks), drawn as plain type tiles in our own style, never with studio logos.
- **Later (not v0.3.x):** owner-editable rows, as Seerr's customisable sliders. Worth a field-notes item.

## 3. Hover and long-press preview cards

| Product | Pattern | How sure |
|---|---|---|
| Netflix (web) | Resting on a card grows it in place into a preview with the key facts and two or three buttons, so you act without leaving the row. Neighbours make room. Detail appears only once the card has finished growing. | Sourced (CSS-Tricks, Gizmodo, Tudum) |
| Netflix (TV, 2025) | The focused tile expands across a large part of the screen with synopsis, runtime and rating up front. | Sourced (Tudum, Engadget) |
| Seerr | Hover scales the card 5% over 300 ms, lays a scrim over the poster and shows year, title, a three-line summary and a full-width Request button. The status badge sits top-right, a media-type pill top-left. | Code (`TitleCard`) |
| Apple TV | The focused poster lifts and scales with a soft shadow; no extra facts. | Common knowledge |

**Borrow:**
- **PreviewCard (v0.3.0):** on desktop, after a 350 ms rest (so sweeping the mouse along a row doesn't set cards off), the poster lifts and a panel opens beside or under it: title, year, certificate, runtime, one line of synopsis, the state in a symbol and a word, and at most two buttons (Play **or** Add/Ask, and Details). Keyboard focus opens it at once.
- **No autoplaying video.** Trailers open on YouTube after a click (F25's rule), and a homelab shouldn't spend bandwidth on previews.
- **Phone:** there is no hover, and long-press is hard to discover and clashes with the browser's own menu. A tap opens a **peek sheet** from the bottom with the same content as the preview card; a second tap or a swipe up opens the full page.
- **Focus lift** is 4% and a brass ring, not a glow: one calm, consistent treatment (Disney+ and Apple TV), tied to tokens.

## 4. Detail pages

| Product | Pattern | How sure |
|---|---|---|
| Netflix (web) | Detail opens as a large sheet **over** the browse page, so closing it returns you to the same row and scroll position. Series show a season picker above a list of episodes with a still, number, title, runtime and a short synopsis. "More like this" follows. | Sourced for the overlay and the grid (TechCrunch, DesignRush); the episode list is common knowledge |
| Disney+ | The page is a hero with one primary action, then tabs under it. Bonus material is a tab under the play button. | Sourced for the tabs under the action (Tom's Guide); the exact tab names are common knowledge |
| Apple TV | A full-bleed hero with the title as logo art, one primary action, a short meta line, then stacked sections: episodes as a row of wide stills, cast and crew as round photos, and an "about" block at the bottom with information, languages and accessibility in columns. | Sourced for the about block (Apple HIG lockups); the rest is common knowledge |
| Seerr | Film: backdrop, poster, status badges, title and year, a line of attributes (certificate, runtime, genres), the action row, then two columns: tagline, overview and crew on the left; a facts panel on the right (ratings, status, the three release dates each with its own icon, language, studios, links); then cast, recommendations and similar. Series add seasons as collapsible rows, newest first, each with an episode count and status. | Code (`MovieDetails`, `TvDetails`) |

**Borrow:**
- **One primary action** in the hero, cream Play when there is a copy (item 53), brass Add/Ask when there isn't. Everything else is a quiet secondary group or under **⋯ More**.
- **Title as logo art** when TMDB has a logo image, with the Archivo title as the fallback and as the accessible name. Long titles scale down by length.
- **The meta line as chips** (year, certificate, runtime, genres, rating, status).
- **Stacked sections in a fixed order,** each with a real heading: Your copy → Seasons and episodes → Cast and crew → Details → More like this. The admin tools (interactive search, subtitles, history) sit behind tabs, as Disney+ puts extras behind a tab.
- **An "about" block in columns** at the bottom (Apple TV): title facts on the left, "How StayArrwhile handles it" on the right, in the body font.
- **Three release dates with their own symbols** (cinema, digital, disc), from Seerr. They matter more here than there: they explain why something isn't downloadable yet.
- **Detail over browse (v0.3.0):** from a row, a title opens as a routed sheet over the page (its own address, so deep links and Back work). Opening the address directly shows the same content as a full page. This is how Back "keeps your place".

## 5. Season pickers and episode lists

| Product | Pattern | How sure |
|---|---|---|
| Netflix | One control above the list names the season and opens a menu of seasons with episode counts. | Common knowledge |
| Disney+ | Seasons as a horizontal row of text tabs over the episode list. | Common knowledge |
| Apple TV | Season as a pull-down in the section heading; episodes as a sideways row of stills. | Common knowledge |
| Seerr | Seasons as stacked disclosures, newest first, with an episode-count badge and a status badge on each. In the request dialog, a table with a switch per season, a select-all switch in the header, episode counts and a status per season; seasons already here or asked for are dimmed and locked. | Code (`TvDetails`, `TvRequestModal`) |

**Borrow:**
- **SeasonPicker (v0.3.1):** a row of season **tabs with a number, a count and a tiny progress bar** ("Season 2 · 4 of 8"), scrolling sideways with ‹ › when there are many, the newest in-progress season selected first, **Specials last**. From 12 seasons up it also offers a "Season…" menu (Netflix's control) so long-running shows don't need scrolling. On a phone the row swipes.
- **Episode rows** with a still, number and title, air date (relative when recent), state in a symbol and a word, quality chips, and an expandable synopsis and "your copy" facts.
- **"Next episode" or "Ended"** as the first thing in the section.
- **The Add dialog's season table** takes Seerr's switch-per-season, select-all and locked rows directly; StayArrwhile's own dialog (v0.2.0) already has per-season asking, so this is a restyle and a merge with "Add with…".

## 6. People and collections

| Product | Pattern | How sure |
|---|---|---|
| Seerr | A person page (photo, short biography, the titles they appear in as a grid with the usual status badges). A collection page (the films in a franchise with a "request the collection" action), and a collection banner on each member film. | Code (`PersonDetails`, `CollectionDetails`, `MovieDetails`) |
| Apple TV | Round cast photos open a person page of their work. | Common knowledge |
| Disney+ | Collection and brand pages are a hero and rows. | Sourced (brand row) |

**Borrow:**
- **CastRow (v0.3.1):** round photos with name and role; director or creator first and labelled.
- **Person page (v0.3.1, small):** photo, a few lines, and "In your library" before "Not here yet", each card with Add/Ask. It is the cheapest "more like this" there is.
- **Collection banner** on a film page ("Part of the Harbour trilogy · 2 of 3 here") linking to a collection page. The page itself can wait for F12 (franchise completion, v0.6.1); the banner and the count ship with the title pages.

## 7. The request flow (Seerr)

**How Seerr does it (code: `TitleCard`, `RequestModal`, `AdvancedRequester`, `StatusBadge`, `RequestCard`):**
- Every poster carries the title's state, and the Request button is on the card itself.
- Asking for a film is one confirmation. Asking for a series shows the season table.
- People with the right permission see an **Advanced** block in the same dialog: quality profile, root folder (with free space), tags, and "request as" another user. Fields with only one choice are hidden.
- The status badge doubles as a progress bar while downloading, and links to the media server once available.
- A request card is a wide tile with the backdrop, the requester's avatar and name, the status, and Approve / Decline on the card.

**Borrow:**
- **Add with… (item 56, v0.3.1):** one dialog for Discover, the title pages and ⌘K. The top half is what everyone sees (what you're getting, and seasons for a series). The lower half is Seerr's Advanced block in our words: profile, folder with free space, monitoring, "search now". Single-choice fields are hidden. One-click Add stays the default; the dialog is behind the ▾.
- **"Add for…"** (Seerr's "request as") for the owner, so a request made on Sam's behalf counts as Sam's and notifies Sam.
- **Requests page (v0.3.2):** pending requests as wide cards with Approve and Decline on the card, the requester named, and the reason a quota or rule held it.
- **FlightCard (v0.3.2):** Seerr's badge-as-progress idea, taken further. One component shows a title in flight everywhere: the harbour board, Activity, Requests, the title page and the poster corner.

## 8. Motion and transitions

| Pattern | Seen in | How sure |
|---|---|---|
| The tapped poster grows into the detail page, and shrinks back on return | Apple TV, Netflix | Common knowledge |
| A hero image drifts slowly (pan and slight zoom) while it rests | Apple TV, Netflix heroes | Common knowledge |
| Focus scales a card a few percent with a shadow, over about 300 ms | Seerr (code), Apple TV, Disney+ | Code / common knowledge |
| Rows load as grey card shapes, then fade in | All four | Common knowledge |
| Hero carousels now play video | Disney+ 2025, Netflix | Sourced, and **not borrowed** |

**The platform, checked for this proposal:**
- Same-document **View Transitions** are Baseline since Firefox 144 (Chrome, Edge, Safari and Firefox all have them). Firefox's first version has no transition *types*, so direction-specific animation needs a fallback (web.dev, Chrome for Developers).
- **TanStack Router** has a `viewTransition` option on `Link` and `navigate`, and `defaultViewTransition` on the router; it calls `document.startViewTransition()` and falls back to a plain navigation where the API is missing (TanStack docs).
- React's own `<ViewTransition>` component was still in the canary channel when checked; the plan doesn't depend on it.

**Borrow:**
- **Poster → detail** as a shared element with the View Transitions API (v0.3.0): the poster keeps its `view-transition-name`, the page cross-fades behind it. No library.
- **Hero slow pan,** already in the Overview since v0.2.2, becomes one primitive used by every hero.
- **Skeletons** shaped like what's coming (cards, hero, rows of text), never a spinner on a page.
- **One set of duration and easing tokens.** Everything stops under reduced motion and under the owner's "Animate" switch, which already exist.
- **Not borrowed:** autoplaying video, parallax tied to scroll, and anything that moves without the person asking apart from the hero pan and cross-fade (which pause on hover and focus, as today).

## 9. Phone layouts

| Product | Pattern | How sure |
|---|---|---|
| Seerr | Bottom bar of four plus "more"; the top bar keeps search; cards are 144 px wide; approve and decline become icon buttons; pull to refresh at the top of a page. Installable. | Code |
| Netflix, Disney+, Apple TV | Bottom tabs of three to five; the hero is a tall poster-shaped card with one or two buttons under it; rows of portrait posters about three and a half across, so the cut-off card shows there's more; detail is a full-screen page with the action pinned in reach. | Common knowledge; Netflix's mobile changes are sourced (Tudum, Android Central) |

**Borrow:**
- **Three and a bit cards across** on a phone (about 104 px posters), so rows read as rows. Today's compact card is 128 px and each has a full-width button under it; the button moves into the peek sheet.
- **A portrait hero** on phones (4:5), with the title, one line and one button. Today's hero is the desktop one squeezed, and the controls for it take a second row.
- **The action bar pinned to the bottom** of a title page on a phone (the Discover dialog already does this), above the tab bar's safe area.
- **Bottom sheets** for everything that is a dialog on desktop: peek, Add with…, Filters (already one), the season menu.
- **Pull to refresh** is not borrowed: pages are live over SSE already.

## 10. Loading and empty states

**Seen across all four:** skeleton rows that match the final layout; rows with nothing in them are left out, not shown empty (Seerr hides "recommendations" and "similar" when empty: code); an error replaces just the row that failed, with a retry.

**Borrow:**
- **Skeleton primitives** for card, row, hero and text block, with a slow shimmer that stops under reduced motion (v0.3.0).
- **Empty rows disappear;** an empty *page* says what would be here and gives one next step (the D2 "Empty" screen's idea, kept).
- **A row that fails says so in place** ("Couldn't reach TMDB · Try again"), and the rest of the page stays up. Discover already degrades this way; the library rows follow.
- **Optimistic buttons:** Add turns to "◐ Asked" at once and rolls back with a plain message if it fails.

## What we are deliberately not taking

- Autoplaying video or sound anywhere.
- "Top ten" ranks, match percentages, or anything that needs watch tracking the app doesn't have.
- Algorithmic rows presented as personal taste. "Because you have Northlight" (v0.2.0) is honest and stays.
- Studio, network or service logos. Tiles are set in type.
- Seerr's purple-to-indigo look, Netflix's red, Disney's blues, Apple's glass-on-everything. The palette stays D2's: ink, brass, teal, the status colours.
- Any wording. Labels stay StayArrwhile's (Docked, At sea, Needs you, Ask).

## Sources

**Apple TV**
- Apple newsroom, "Apple TV brings a beautiful redesign…" (June 2025): https://www.apple.com/uk/newsroom/2025/06/apple-tv-brings-a-beautiful-redesign-and-enhanced-home-entertainment-experience/
- 9to5Mac, "Apple's TV app gets fresh design in iOS 26 and tvOS 26": https://9to5mac.com/2025/07/16/apples-tv-app-gets-fresh-design-in-ios-26-and-tvos-26-heres-whats-new/
- AppleInsider, tvOS 26 review: https://appleinsider.com/articles/25/09/14/tvos-26-review-high-on-polish-light-on-new-features-for-apple-tv
- PCWorld, "Apple TV isn't changing much in 2025": https://www.pcworld.com/article/2847724/apple-tv-isnt-changing-much-in-2025.html
- Apple Human Interface Guidelines, lockups and Top Shelf: https://developer.apple.com/design/human-interface-guidelines/top-shelf

**Netflix**
- Netflix Tudum, the new TV layout: https://www.netflix.com/tudum/articles/netflix-new-tv-layout
- Netflix Tudum, how to use the new homepage: https://www.netflix.com/tudum/articles/netflix-new-homepage-layout-user-guide
- Engadget, "Netflix overhauls its TV app…": https://www.engadget.com/entertainment/streaming/netflix-overhauls-its-tv-app-with-a-fresh-ui-and-responsive-recommendations-121511958.html
- Android Central, the redesign and the phone feed: https://www.androidcentral.com/streaming-tv/netflix/netflix-announces-new-tv-experience-gen-ai-phones
- TechCrunch, "Netflix's upgraded website goes live" (2015, the in-place detail pane): https://techcrunch.com/2015/06/15/netflixs-upgraded-website-goes-live
- Gizmodo, ten years of the Netflix layout: https://gizmodo.com/netflix-redesign-10-years--1851524613
- DesignRush, "Inside Netflix's UX design": https://www.designrush.com/best-designs/websites/netflix-streaming-platform

**Disney+**
- Disney+, "The Disney+ app just got an update": https://www.disneyplus.com/explore/articles/disney-plus-app-redesign-new-features
- Tom's Guide, "Disney Plus just got a major redesign": https://www.tomsguide.com/entertainment/disney-plus/disney-plus-gets-a-major-redesign-heres-whats-changing
- Engadget, "Disney+ design and navigation changes are on the way": https://www.engadget.com/entertainment/streaming/disney-design-and-navigation-changes-are-on-the-way-165513106.html
- Tom's Guide, the Extras tab: https://www.tomsguide.com/how-to/disney-plus-hidden-features-how-to-access-extra-content-special-features-and-more

**Seerr** (open source, MIT; read for patterns, no code taken)
- Repository: https://github.com/seerr-team/seerr (develop, `src/components/`: `TitleCard`, `RequestModal`, `AdvancedRequester`, `Layout`, `Sidebar`, `MobileMenu`, `MovieDetails`, `TvDetails`, `StatusBadge`, `Discover`, `RequestCard`, `PersonDetails`, `CollectionDetails`)
- Docs: https://docs.seerr.dev

**Motion and the platform**
- web.dev, same-document view transitions are Baseline: https://web.dev/blog/same-document-view-transitions-are-now-baseline-newly-available
- Chrome for Developers, "What's new in view transitions (2025 update)": https://developer.chrome.com/blog/view-transitions-in-2025
- Chrome for Developers, same-document view transitions: https://developer.chrome.com/docs/web-platform/view-transitions/same-document
- TanStack Router, navigation guide (`viewTransition`): https://tanstack.com/router/latest/docs/framework/react/guide/navigation
- CSS-Tricks, the hover-expand row: https://css-tricks.com/?p=305681
