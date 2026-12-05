# StayArrwhile v0.3.2 (pre-release)

v0.3.2 is the second part of **the new look** (field notes F25, `design/f25/`): the film and series pages. It answers F24 ("everything is competing for attention, but nothing looks good or stands out") and item 56 (Add never asked which profile to use).

- **One page per title** that reads well and says what you have: a clear hero, one main button, **Your copy**, cast and crew, a calm details list, and for a series a season picker you can't miss.
- **Add with…**: an arrow beside every Add opens the profile, folder, seasons and "search now". One click still adds with your defaults.
- **Collections** on Films.
- **Read file details**: StayArrwhile now reads what each file really is (resolution, HDR, audio, subtitles). It starts by itself after the upgrade and works through your library in the background. See [The file details job](#the-file-details-job-and-how-to-pause-it).

**Nothing about searching, grabbing, importing or renaming changed.** v0.3.3 finishes the new look with your Home, Activity, Requests and the admin pages.

It is still a pre-release for testing on your own setup, not 1.0. The [v0.3.1](release-notes-0.3.1.md) and earlier notes still apply in full.

## Read this first: what moved where

Every old address still works: `/films/12`, `/series/7` and links in notifications all land on the title's new page.

| You used to… | Now |
|---|---|
| Open a film from the library and get a **different page** from the one Discover showed | There is **one page per title**, whether you have it or not. From any poster it opens over the page you're on; Back or Escape returns you to the same place. |
| Press **Search**, **Automatic search**, **Edit**, **Refresh** or **Delete** in a row of buttons under the title | Press **⋯ More** beside the main button. Remove from library… is last in the list and still asks first. |
| Scroll down to **interactive search**, **Subtitles** and **History** | They are **tabs** under the hero: Releases · Subtitles · History. Only you and admins see them. Each has its own address. |
| Read the **info strip** of small boxes (Profile, Minimum score, Delay profile, Path…) | **Details** is a plain list: dates, studio or network, language, collection, links. Your settings for the title are a quieter group under it, **How StayArrwhile handles it**, with Edit. |
| Look at the **On disk gauge** for a film's quality, size and group | **Your copy**: what the file is, in words and chips, then its size, group, when and where it came from, its name and its folder with a Copy button. |
| Change season with the **small strip** ("Specials · 0/46 \| S1 · 20/20") | The **season picker**: a card per season with its count and progress, arrows to step through, Specials last. A long series also gets a **Season…** menu. On a phone, swipe. |
| Read a series' **coverage dial** | It is gone. Each season's card says how much of it is here. |
| See an episode's subtitle marks (`● en ○ cy`) in the episode table | The episode's row says what is inside the file ("Subs: EN, CY"). Each language's state and its actions are on the **Subtitles** tab, grouped by episode. |
| Press **Open** on a preview card for a title you have | Press **Details**. It is on every card now, and opens the same page. |
| Pick a profile for a new title in the **search box's add form** | Press the **arrow beside Add** (anywhere Add appears). The search box uses the same dialog. |

## New: film and series pages that read well (F24)

- **Before:** the title, the facts and the overview sat on the backdrop with too little behind them; eight small boxes of equal weight followed; cast, crew and most of what the file is were missing.
- **Now, from the top:**
  - **The hero.** The backdrop edge to edge with a stronger scrim, so every word keeps its contrast on any artwork (a test measures it on white). A Back chip, where the title stands as a symbol and a word ("● In your library · cutoff met"), the title sized to its length (or its logo, when TMDB has a light one), and the facts as chips: year, certificate, runtime, genres, rating.
  - **One main button.** Cream **Play** when you have a copy and a media server to play it on; otherwise brass **Add** (or **Ask**). Beside it, quietly: **Trailer ↗** and **⋯ More**.
  - **Your copy** (below).
  - **Cast and crew**: the director first (a series' creators first), then the cast, then the writers. Press a face for that person's page.
  - **Details**, then **More like this**.
- **Trailers are a link out.** Trailer ↗ opens YouTube in a new tab. StayArrwhile never embeds a player and never contacts YouTube itself.
- **A title you don't have is the same page.** In place of Your copy it says where the title stands: not out yet, asked for (with the request's four steps), being looked for, or at sea with its progress. If a search found nothing good enough, it says why.
- **If TMDB can't be reached,** a title you have still opens, from what the library already knows, with one line where the cast would be.

![A film's page before and after, on a computer](brand/release/0.3.2/film-1440.webp)

### Your copy

- **What the file is:** resolution, source, video codec, HDR or Dolby Vision, audio format and channels, languages and the subtitles inside it, as chips. Subtitles you want but don't have yet say so.
- **Against your profile, in words:** "Cutoff met · Remux-2160p" or "Below the cutoff", with a sentence on what happens next ("Still looking for Bluray-1080p", or "a better-scoring Bluray-1080p" when the quality is already right). When the profile has a score to reach there is a small dial and "Score 1800 of 2500".
- **The rest:** size, length, release group, when it was imported and from which indexer, the file's name, and its folder with a **Copy** button.
- **Where the facts come from** is said under the chips until the file itself has been read: "As Radarr read it", or "From the release name".
- **What the household sees:** the watching facts only (quality, HDR, audio, languages, subtitles, size, length). The file's name, folder, release group, score and where it came from are for you and admins. The server doesn't send them to anyone else, so they aren't in a member's browser at all.

### Series: seasons and episodes

- **Next episode first**, on its own strip: when it airs, which one, and what will happen to it. A finished series says when it ended.
- **The season picker** opens on the newest season that has episodes. Arrows, Left and Right on the keyboard, Home and End, a swipe on a phone; Specials is last. From seven seasons there is also a **Season…** menu.
- **Wider episode rows:** a still, the number and title, the date, where it stands as a symbol and a word (● Here, ◐ At sea 62%, ▲ Wanted, ○ In 7 days), and what the file is. Press a row for the synopsis and the file's details. Anime shows the absolute number too.
- **"Nothing is missing from season 2, so there is nothing to search for"** replaces the dimmed Search button that didn't say why. A season you don't follow says so, with a **Follow season 2** button.
- **History** for a title brought over from the old apps says "Imported from Sonarr on 21 Nov", not "Nothing has happened yet".

![A series' page before and after, on a computer](brand/release/0.3.2/series-1440.webp)

![A film and a series on a phone, before and after](brand/release/0.3.2/phone-390.webp)

## New: Add with… (item 56)

- **Before:** Add on Discover added the title at once with the default profile. Only the search box asked.
- **Now:** Add is a button with an arrow, everywhere a title can be added: Discover's spotlight, a poster's card, a title's page and search.
  - **One click** adds with the defaults from Profiles · Defaults, exactly as before. Hands-off stays the default.
  - **The arrow** opens **Add with…**:
    - **What to get** (a series): each season as a switch. Seasons you already have or follow are locked. **Future seasons** follows the series as it continues; with every season off and Future seasons on, only episodes that haven't aired yet are followed.
    - **How to get it:** the quality profile (the default is marked, with a link to change it), the folder with its free space, **Add it for** (someone in the household: it counts as theirs and they're told when it's ready), **Follow it** (a film), and **Start looking as soon as it's added**.
  - A field with only one choice isn't shown.
  - **It remembers your last choice** for films and for series, and opens on it next time. One click never uses it: one click is always Profiles · Defaults.
- **Requests:** Approve has the same arrow, "Approve with…".
- **A title that is listed but not followed** (added with "Follow it" off) says **Follow** in place of Add: the same button and dialog.
- **The household** keeps one-click Ask. They get the arrow for a series (to pick seasons) or when their account allows more than one profile. Only you and admins can choose a folder, who it is for, or whether it is followed and searched; the server refuses those from anyone else.

![Add with… on a computer and on a phone](brand/release/0.3.2/add-with.webp)

## New: Collections, and pages for people

- **Films has a Collections row** when your library has two or more films of a collection: "○ 2 of 3" or "● All 3", with "films in the library" under the name, the fullest first. (A film counts when it is followed or has a file.) Press one for its films in release order. A film in a collection says so on its page.
  - Collections are filled in for the films you already have by a one-off job, **Read film collections**, which starts by itself after the upgrade (one TMDB request per film, inside the usual rate limit).
  - "Add the missing ones" comes later (F12).
- **A person's page** (press a face): what they're known for, a few lines about them, their titles in your library, then the rest of their work.
- **Kids' accounts** see only titles within their limit on both.

## The file details job, and how to pause it

Until now StayArrwhile kept what a release's name said about a file, and little else for files it imported itself. From v0.3.2 it reads each file with ffprobe.

- **What it does.** **Read file details** goes through your films and episodes one file at a time and stores what it finds (resolution, codec, HDR, audio and subtitle tracks, length) in StayArrwhile's database.
- **It only reads.** It never changes, moves, renames or deletes a file. Nothing is written to your media folders.
- **It starts by itself** about a minute after the upgrade, then checks once a day for new or changed files. New imports are read straight after they land.
- **It is slow on purpose.** It follows **Background work** on System:
  - **Gentle** (the default): three files a minute. A library of 3,000 files takes about 17 hours.
  - **Normal**: thirty files a minute. The same library takes under two hours.
- **It gives way.** It waits while an import is running, and runs at the lowest priority, so Plex and everything else come first.
- **It picks up where it stopped** after a restart, and skips files that haven't changed since they were read.
- **To pause it:** The bridge · **System** · **File details** · **Pause**. It stops after the file it is on and stays paused, through restarts and the daily schedule, until you press **Resume**. The same panel shows how many files are read.
- **Until a file is read,** its page shows what Radarr or Sonarr read for files that came from them, or what the release name says, and tells you which.
- **A file that can't be read** (damaged, or not really a video) keeps the facts from its release name and says so. It is tried again if the file changes.
- **If ffprobe is missing** (it is included in the Docker image), the panel says "▲ ffprobe missing", System's health checks say how to fix it, and pages keep using release names.

## Small changes

- A switch is announced by its label and its state ("Season 2, on"), no longer twice.
- Two people with the same name in "Add it for" are told apart by their sign-in name.
- A title's page has no stat tiles; the last of the phone's half-empty tile rows went with them.

## Upgrading

- **The database is upgraded once** when this version starts (schema 15 to 17): columns for the file details, each film's collection and tagline, each episode's still, and your last "Add with…" choice. As always, a backup is taken first.
- Upgrade with the bundle's `install.cmd`, as before.
- **After the upgrade, two background jobs start by themselves:** Read file details (above) and Read film collections. Both are gentle and can be left alone. To hold the first one, use Pause on System.
- Bookmarks to `/films/…`, `/series/…` and `/discover/title/…` keep working.
