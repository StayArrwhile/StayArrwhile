# StayArrwhile v0.3.3 (pre-release)

v0.3.3 is the last part of **the new look** (field notes F25, `design/f25/`): your Home, Activity, Requests and the admin pages behind The bridge. With it, every page has moved. It also brings **item 62**: an Add indexer picker you can search, which says what a site needs before you save it.

- **One card for anything in flight.** A download, an import or a request on its way looks and reads the same on Home, in the status tray, in Activity, in Requests and on the title's own page.
- **Your Home, re-ordered:** something to watch first, then **Needs you** with the fixes right there, then the harbour board.
- **Activity and Requests** open with a sentence and put what needs you first.
- **The admin pages, laid out for clarity:** real headings, settings in groups with a sentence of help, "On this page" on the long ones, and each page says how it saves.
- **The Add indexer picker** (item 63's EXT is in it, marked "needs FlareSolverr").

**Nothing about searching, grabbing, importing or renaming changed.** No setting changed and no field was renamed: only where things sit and how they read.

It is still a pre-release for testing on your own setup, not 1.0. The [v0.3.2](release-notes-0.3.2.md) and earlier notes still apply in full.

## Read this first: what moved where

Every old address still works: `/settings/indexers` lands on the Indexers page's settings, `/settings/profiles` on Profiles, and links in notifications land where they always did.

| You used to… | Now |
|---|---|
| Open Home to the **"Calm seas" or "Now arriving" headline** and the library pressure dial beside it | Home opens on **the latest arrival** with Play (or tonight's episode). The pressure dial is in the **instruments**, at the bottom of Home, with disk. |
| Read **This week's four counters** | One sentence under the hero: "This week 3 films and 12 episodes docked, 48 GB in all, 2 more than the week before." |
| Scroll to **Needs you** under the instruments, then open Activity to fix anything | **Needs you is second**, straight under the hero. A stuck import shows its fixes right there; a request has **Approve**, the arrow for **Approve with…**, and **Decline**. |
| Use the **Wanted** rail's Films · Series · Music links and **Search all missing** | They sit under **Library pressure** in the instruments. |
| Look at the **Requests** rail on Home | Waiting requests are in **Needs you**; everything else is on Requests. |
| Read the **harbour board's split-flap rows** | The board is **cards**, the same card a download has everywhere. |
| Open the **status chip** for a list of lines | The tray shows the same **Needs you cards and flights** as Home, then "See all in Activity". |
| Read Activity's **throughput and client gauges** and the **pipeline band** | A sentence ("2 at sea, 1 unloading and 1 needs you."), then **Needs you**, **At sea**, **Waiting** and **Lately**. Want the old dense list? **Table** at the top keeps the queue's columns and sorts by any of them. |
| Pick a **profile** and type a **note** on each waiting request | One click on **Approve** uses the profile the card names. The **arrow** opens "Approve with…", which has the profile, the folder and the **note**. **Decline** asks for an optional reason. |
| Use the **Users** table and **Invite user** on Requests | They're on **People** (The bridge · Set up · People). |
| Switch between **Indexers** and **Indexer settings** | **One Indexers page.** Search and FlareSolverr, rate limits, the feeds for other apps and the Cardigann definitions are groups under the table. **Download clients** are on Connections only. |
| Read **"▲ 1 down"** beside Indexers | It says which: **"▲ 1 resting"** (it comes back by itself) or **"✕ 1 failing"** (it needs you). A resting indexer no longer counts in the chip's "need you". |
| Pick an indexer site from a **dropdown of 559** | **Add indexer** opens a picker you can type into (below). |
| Look for the **Media management** page | It's called **Files and naming** now, as The bridge already called it. **Users** is called **People**. |
| Read System's **CPU, memory, database and queue dials** | System opens with the **health checks**. The resources are readings with a sentence each, further down. |
| Read Coming up's **lanes, legend and coloured squares** | **Storm warnings come first**, then the days that have something due, as columns of posters. Series, Films and Music are a **filter**. Days with nothing are said in one line. |
| Read an artist's **coverage dial** | It's gone: the pill under the name says "5 of 6 albums here · 1 missing". |

![Home before and after, on a computer](brand/release/0.3.3/home-1440.webp)

## New: one card for anything in flight

- **Before:** the same download said "52%" on Home, "↓ 52%" in Activity's queue, "Searching" in Requests and "At sea: 52% of 6.0 GB" on its page, and a stuck one could read "Stalled: no peers are sending data" in one place and "Import blocked" in another.
- **Now:** one card, in three sizes, says it the same way everywhere, in the harbour's words: **○ Waiting**, **◐ At sea 62%**, **◐ Unloading**, **▲ Delayed** (with why: "No one is sending it right now", "Sample only"), **● Docked**, or **✕ Lost** (only when nothing will try again). A failed download that StayArrwhile is already replacing says **○ Waiting · The download failed; looking for another copy**.
- **The household's cards** never name your indexer or download client.

![One download on Home, in the tray, in Activity, in Requests and on its page](brand/release/0.3.3/one-download.webp)

## New: Activity and Requests put what needs you first

- **Activity:** Needs you first (each card says what happened and has its fix), then what's at sea, what's waiting (for a free slot, or held by a delay profile until a time), and Lately (the history, sorted by any heading).
- **Requests:** Waiting for you, then On their way (the same cards), everyone's allowance as a small dial, Arrived as a row of posters, and every request in a table with its filters.
- **For the household:** each of their requests is a card with its four steps, and **Play** once it's ready. Their Requests tab only shows a number when something is ready for them.

![Activity and Requests before and after](brand/release/0.3.3/activity-requests-1440.webp)

## New: the admin pages, laid out for clarity

- **Every settings page** (General, Files and naming, Connections, Notifications, People, Profiles) is a set of groups: a heading and a sentence of help beside the fields. The long ones have **On this page**. Under each title, a line says how the page saves, so there's no guessing.
- **No more capitals and code font** for labels and help: they're in the reading face now. Every field's label still says exactly what it said, so muscle memory works.
- **Profiles** is one page: quality profiles, defaults, qualities, custom formats, the score preview, and subtitle (or metadata) profiles.
- **System** opens with the health checks, each with its fix.

![Indexers and a settings page before and after](brand/release/0.3.3/bridge-1440.webp)

## New: the Add indexer picker (item 62)

- **Search it.** Type to filter 559 sites; filter by Public, Semi-private and Private, and by Films, TV and Music. A **Popular** row comes first.
- **Know before you save.** Each site shows its language, a line about it, and what it needs. Pick one and it says in words: no account, your username and password, a browser cookie, or FlareSolverr (and whether yours is answering right now). The site's **mirrors** are one-click choices.
- **A failed test says why and what to do:** it couldn't reach the site (try a mirror, or check your VPN or your provider's block), the sign-in was refused, the site wants a captcha (paste its cookie from your browser: sites with a captcha at sign-in now have a Cookie field), or it's behind a browser challenge (FlareSolverr is off or down). If the site can't be reached right now, **Save it switched off** and come back to it.

![The Add indexer picker](brand/release/0.3.3/picker.webp)

## On a phone

Everything above works at phone size: Home's Needs you and board stack, Activity's cards are full width, the settings groups put their help above their fields, and Coming up keeps its day-by-day agenda.

![Home, Activity and Requests on a phone, before and after](brand/release/0.3.3/phone-390.webp)

## Small changes

- Coming up's tags use the five status symbols (○ auto-grab armed; ● for a fixed warning).
- A followed film or series with no file says **▲ Wanted** everywhere (it said "On its way" on collection and person pages).
- A request's "What happens next" says where its download is in the same words ("Found. At sea, 62% done.") and no longer names your indexer.
- A series' episode rows keep their file chips on one line on a wide screen.
- **The status chip, the tray and Home's Needs you give the same number.** It covers held-up imports, requests waiting, storm warnings and failing checks. A resting indexer isn't in it: it comes back by itself. "At sea" counts only what is downloading or being placed.
- **A resting indexer says "▲ Resting until 14:20"** on every page, with its reason where there's room. An indexer you switched off says "○ Switched off".
- **System's checks say how things stand in a word:** "● Reachable · 0 ms", "● 3 of 5 answering", "● Backed up Mon 03:00".
- **Status lines** such as "● Saved 11:01" are in the reading face, not capitals.
- **General · Interface no longer has "Open in viewer mode for members".** It did nothing since v0.3.0: everyone gets their own Home.
- Coming up and the music pages say "followed", not "monitored".
- Found on the way, for a later patch: a release you removed can't be grabbed again by hand (field notes item 69).

## Upgrading

Nothing to do: no new settings, and the database's schema didn't change. Install as usual (Docker: pull and restart; Windows: unzip the bundle over the old one). Bookmarks to the old pages keep working.
