# Decision engine — parsing, profiles, custom formats, grabbing and upgrading

This is the heart of the product and the biggest risk. Build it test-first.

## 1. Pipeline
```
candidate releases (RSS / search / manual)
  → parse(title)                              → ParsedRelease
  → map to library item(s)                    → film | episode(s) | album
  → evaluate specs (all run, all reasons kept) → accepted? + []Rejection{code, message, permanent}
  → score: quality rank, custom-format score, preferences
  → rank accepted                              → best per item
  → apply delay profile                        → grab now | pending until T
  → send to client                             → downloads row + release.grabbed event
```
Manual search (the Film screen's release table) runs the same pipeline and shows **all** candidates. Accepted ones are ranked; rejected ones show their reasons in plain English, e.g. "Wrong language: German, profile wants English".

## 2. Parser (`internal/parser`)
Input is a release title, plus optional indexer metadata (category, size, publish date, seeders, grabs, tvdb/tmdb/imdb ids, languages). Output is `ParsedRelease`:

- **Identity**
  - `title`, `year`, `edition` (e.g. Director's Cut, IMAX)
  - `series` fields: `season`, `episodes[]`, `absoluteEpisodes[]`, `airDate` (daily), `isSeasonPack`, `isMultiSeason`, `special`
  - `music` fields: `artist`, `album`, `year`, `isDiscography`
- **Quality**
  - `source` (CAM, TS, TV, WEB-DL, WEBRip, HDTV, Bluray, Remux, DVD)
  - `resolution` (480/576/720/1080/2160)
  - `modifier` (REMUX, BRDISK, RAWHD)
  - `revision` (version, proper, repack, real). A word of a title isn't a revision (v0.4.5): a film called "The Proper Film" or "REAL STEEL", a series called "Proper Manors" and an episode called "A Proper Send Off" are read as version 1, the titles masked as they are for languages. The word that ends a title is still read as a tag, where tags go ("Film.PROPER.2024", "S01E01.Pilot.Proper.720p"), and so is one with only tags written in Title Case after it in the episode's title (a source, codec, edition or flag, a language, or the release group when every word before it is a tag: "S01E01.Proper.Bluray", "Repack.German.Dubbed", "Repack-Ntb"), and a tag after the title. One title word after it makes it the title's ("A Proper English Breakfast", "Proper Internal Affairs", "The.Proper-Way"). A file's revision is recorded the same way (`parser.ParseFileQuality`: the import, Found on disk), and a file recorded before as a proper from a title word is read again from the name of the release it came from (`library.ExistingFromRow`), so a file and the releases it is compared with agree.
- **Format details:** `codec` (x264/x265/AV1), `audio` (AAC, DD, DD+, TrueHD, DTS-HD MA, Atmos, FLAC/MP3 + bitrate for music), `hdr` (HDR10, HDR10+, DV, HLG)
- **Release info:** `languages[]` (from tokens such as MULTi, GERMAN, ITA, NORDiC, plus indexer flags), `releaseGroup`, `hash/flags` (internal, scene, sample, subbed/hardsub)
- **Altered pictures (v0.4.5, `parser.Altered`):** `flags.upscaled` and `flags.interpolated`, read from the name alone, by the engine and the title page alike.
  - An underscore parts words here as it does for the quality ("Northlight_2003_2160p_AI_Upscaled").
  - Upscaled: words that only ever mean an upscale count anywhere, even before the year or as the last word after a hyphen ("AI Upscaled", "AI-Enhanced", "AI 4K", "AI Remastered", "Topaz AI", "ESRGAN", "4KUpscale"), the tools' names glued to a word too ("RealESRGAN", "RealESRGAN_x4plus", "TopazAI_Proteus"); a word a title can hold too ("Upscale", "Up-scaled", "Upscaler", "Topaz", "Upconvert", "Reescalado") counts only after a resolution or source token, where tags go, or in a film's name after its last year ("Film.2003.Upscaled.2160p"), so a film called "Upscale Living" or an episode called "The Upscale Hotel" isn't one. Neither counts after a denial ("Not an", "No AI", "Never", "Without"), and the bare word not as the release group ("x264-Upscale").
  - Interpolated: "Interpolated" and the like anywhere; RIFE or SVP (the tools, in capitals: "Rife" is a word of a title), or a frame rate only interpolation gives a film (50, 59.94, 60, 90, 120, 144 fps, "1080p60", "60p", "-60FPS"), after the year or a tag. A frame rate counts for a film only (live TV is broadcast at 50 or 60 fps) and not when the name says HFR or "High Frame Rate"; HFR clears a bare frame rate only, never a name that also says Interpolated, RIFE or SVP. A film shot at 60 fps whose name doesn't say HFR reads as interpolated; its refusal says how to take it.
  - An upscale keeps the quality its name gives (an upscaled WEB-DL 2160p is WEBDL-2160p); the Upscaled and Interpolated custom formats (§4) are what keep them out. "WBDL", a misspelt WEB-DL, reads as WEB-DL, and "1080p60" as 1080p.

Implementation:
- Normalise, then an ordered list of regex families (port the structure of Sonarr's `Parser.cs`, `QualityParser.cs`, `LanguageParser.cs` and Radarr's movie parsers). First match wins per family. Each family is unit-tested.
- Title matching uses cleaned titles: lowercase, strip punctuation and "the", transliterate, plus alternative titles from TMDB and scene mappings.
- A film name with no year ("Dune.2160p…") is taken only when nothing makes it ambiguous: the indexer's TMDB or IMDb id names the film, or neither the library nor TMDB has another film of that title. Otherwise it's refused in words ("No year in the name, and there's more than one film called Dune (1984, 2021)"), and the importer asks the same of a download grabbed before (items 125 R1-10, 149).
- Anime: absolute numbering plus a mapping table (TMDB episode groups first; an optional AniList/AniDB mapping file later).
- **Corpus:** `testdata/parser/{tv,film,anime,music}.jsonl`, one `{title, expected}` per line. Seed it by extracting the `[TestCase(...)]` attributes from the Sonarr/Radarr test suites with a script (GPL-3.0; keep attribution in `testdata/parser/README.md`). Target at least 3,000 cases before phase 2 ends.

## 3. Qualities and profiles
- **Quality definitions** have a rank, plus min / preferred / max MB-per-minute used for size limits. Defaults follow Sonarr/Radarr.
- **Profiles:**
  - Ordered allowed qualities (items or groups) and a **cutoff**.
  - `upgradeAllowed`.
  - Score settings: `minFormatScore`, `cutoffFormatScore` and `minUpgradeFormatScore`.
  - Language.
- **Upgrade rule.** A candidate is an upgrade if either:
  - its quality ranks higher than the existing file's and the existing file is below cutoff, or
  - its quality is equal and its CF score is at least `existing + minUpgradeFormatScore`, while the existing score is below `cutoffFormatScore`.
  
  Propers and repacks of the same quality are upgrades unless disabled, as in Radarr. A repack is a group's fix of its own release, so it counts only when it is by the file's own release group (compared ignoring case; with either group unknown, it doesn't). A proper fixes another group's release, so any group's counts. Neither counts with a lower CF score than the file's (v0.4.5): a proper by a group the profile scores down mustn't replace a file that scores better. One that doesn't count can still be an upgrade on its score, as any release of the same quality can; the rejection says why it didn't count. On an anime series a new version (v2) is a group's fix of its own release too, as in Sonarr, so it counts only by the file's own group. The queue check judges a release beside a queued one the same way, with the queued release's group. A file's group is the grabbed release's, else its own name's (a video named without the group is common); files recorded before v0.4.5 with none fall back to the group of the release they came from. The import takes the grabbed release's revision when its video's name says less (a repack named as the first release was). With *Treat like any release* (`doNotPrefer`) the revision is left out of the upgrade rule altogether, as in Radarr: a proper is no upgrade by being one, and an older revision with a better score is. Corpus: `testdata/decision/propers.jsonl`. Once cutoff (quality + score) is met, stop searching.

  A 2160p release that names no source ("Film.2024.2160p.x265") has a quality guessed from its resolution alone (HDTV-2160p, which ranks above Remux-1080p), and a fake 4K hides behind such names (v0.4.5):
  - It is **not an upgrade** over a file whose release name or file name says its source. It may fill a title with no file, or replace a file whose quality is a guess too.
  - When releases are ranked against each other, and when an upgrade or the cutoff is judged, it counts **just below a named Bluray-1080p** (`Profile.rankAt`): with no file, a true Remux-1080p or Bluray-1080p wins over it (it still wins over a WEB-DL 1080p, and takes a title when nothing named is offered); once it is the file, it is below a Bluray-1080p cutoff, and a named Bluray-1080p, Remux-1080p or 2160p replaces it. Its stored quality doesn't change, and a 2160p that names its source ranks where the ladder puts it.
  - A library file counts as a guess (`ExistingFile.SourceGuessed`, `library.FileSourceGuessed`) when its release name (the scene name, else its file name) doesn't say its source and its quality is the one that name would guess. The release name alone decides when there is one: a file the app renamed "Film (2024) [HDTV-2160p].mkv" carries its guessed quality in its new name. The release name is read as stored, without an extension it was stored with, and, while the file still has that name, with the file's own extension: Found on disk reads a quality from a file's whole name, where `.mkv` guesses WEB-DL, and keeps the name without it. A file whose quality came from elsewhere (its own name at import, Radarr, its folder) is known. Every cutoff check (the upgrade search, the title page, the forecast, bulk edits) passes it; those that check every film parse only 2160p files' names.
  - The importer's upgrade check judges a finished download the same way (`decision.IsUpgradeOf`): a 2160p whose names give no source ranks below a named Bluray-1080p, and doesn't replace a file whose source is known. The engine judges a release over the file, and beside a release already downloading (the queue check), with that one rule, so a 2160p that names no source isn't grabbed beside a queued release whose source is known only to be turned down at import.
  - At 1080p and below a guess ranks and upgrades as before, so a fansub 1080p (which names no source) still replaces a WEB-DL 720p.

  Corpus: `testdata/decision/guessed.jsonl`.

### Quality fallback over time (F16, v0.4.3)
A profile has a **fallback**: what it settles for once a title has had no file for a while.
- `allow`: qualities accepted on top of the profile's own (by default the rung below: 720p for a 1080p profile, 1080p for a 2160p one; none for Any).
- `afterDays` (default 14): how long a title is missing before the fallback starts.
- `minSeeders`: a lower torrent floor while it's on (by default a quarter of the profile's, at least 1). The indexer's and Media management's minimums still apply.

The autopilot's **Lower the bar** area turns it on per title (Off / Ask me / Automatic, default Automatic): a film, a series or an album missing for `afterDays`. It looks every hour and lowers the bar for at most 20 titles a round, the longest waiting first, each written to the log and searched (the missing search's batch), so an install with hundreds of long-wanted titles doesn't send its indexers hundreds of searches at once. Ask me raises one card per profile; its "Lower the bar for N" turns it on for all N and searches the first 20, and the missing search finds the rest. The owner can turn it on or off on the title page. A title's wait counts from the latest of when it was added, when it was available or aired, and when it lost its file (`missing_since`, which triggers set however the file goes; v0.4.4, item 157 D-7), so a title that has only just lost its file waits again. The engine's `Context.FallbackOn` then applies it to releases for a title **with no file** only; a title that has a file never takes a fallback quality as an upgrade. For a series, `Context.FallbackEpisodes` narrows it to episodes that have each waited `afterDays`, or were already missing when the owner lowered the bar: an episode that aired today isn't taken at a fallback quality and replaced an hour later. A release the fallback lets in is marked `fallback` and ranks after any release that passes on its own. The cutoff doesn't move, so the fallback's file is upgraded as soon as a release the profile itself wants turns up (the title page says "Fallback copy, upgrading"). So a profile with upgrades off has no fallback (v0.4.4, item 157 D-6): what it took would be kept for good. The engine, the autopilot and the title page all leave it out, and the profile editor says why. A title's fallback ends once it has its file (a series: every aired, monitored episode; an album: any track); an owner's "Back to the profile's own" stays while the title is in the library, and the autopilot never lowers that title again. Ask me's "Keep waiting" asks again after another `afterDays`. The profile editor shows the fallback (a suggestion worked out from the ladder until the owner changes it), and `GET`/`PUT /api/v1/fallback/{kind}/{id}` is the title page's switch. Corpus: `testdata/decision/fallback.jsonl`.

### Disk-aware choices (F18, v0.4.3)
As a root folder fills up, the autopilot's **Save disk space** area (Off / Ask me / Automatic, default Automatic) moves it through two stages, checked every 5 minutes and written to the log on each change:
1. **Smaller releases**, below `smallerBelowGb` free (0: three times the Media management free-space floor, 300 GB with the default 100 GB floor), or when the storm forecast's disk rule sees the folder below the floor within two weeks. Ranking prefers a much smaller release of the same quality (§6); nothing is rejected for its size that wasn't before.
2. **Upgrades paused**, below `upgradesBelowGb` free (0: twice the floor). A release that would replace a file is held with the temporary rejection *upgrades paused* (§5); titles with no file are still grabbed, so the room left goes to what the owner doesn't have yet.

At the floor itself the existing free-space spec stops every grab for that folder, whatever the stage. With room again (above the first threshold, and no forecast) the folder goes back to normal and the log says so. Ask me raises one card per folder (*Save space* / *Not now*); nothing applies until the answer, and the answer is forgotten once the folder has room again. The manual path is **Pause upgrades now** in Settings · Autopilot: it pauses upgrades everywhere whatever the mode, until it's turned off. The engine sees the stage as `Context.Disk` (`PreferSmaller`, `PauseUpgrades`, `Why`), filled in by the search for the title's root folder (the longest matching path). `GET /api/v1/autopilot/disk` shows each folder's stage. Corpus: `testdata/decision/disk.jsonl`.

### Files that don't fit their profile (v0.4.5)
The upgrade search only ever looks for something better, so a file that breaks its profile as the profile stands today stays for good: one grabbed while its size was misread (#184), before a format was added, or under a profile it has since moved to. `decision.CheckFit` reads a library file the way a grab reads a release (the same formats, size limits and ladder; its release name, else its file name; its quality, languages and real size), so a file that doesn't fit is one the engine would turn down as a release today. Languages the library has only as "unknown" are read from the name instead. A file doesn't fit when:
- its **quality** is one the profile doesn't take and no upgrade will replace: above anything the profile takes, at or past its cutoff, or under a profile with upgrades off. A quality below what the profile takes isn't flagged: the upgrade search replaces it.
- it is more than **5% over its quality's size limit** for the runtime it is held to: a film's, or an episode file's episodes' together (each its own, else the series'), or the length read from the file when that is longer (an extended cut, a double-length finale), up to twice the runtime (six hours when none is known: a length read wrong doesn't make any size fit). With no runtime known it isn't judged by size.
- **formats scored below zero** pull its score under the profile's minimum, or, under a minimum above zero, below zero. A size condition counts only when it holds whichever way the size is rounded by 5% (indexers round: a "9.9 GB" release is often a 10.05 GiB file). A score that is under the minimum without the negative formats (a renamed file whose name lost the group a format rewards) isn't held against it, and nor is a format that matches only on what the name lacks (every matching condition negated: "no release group").

The quality and size rules apply unless the quality is only a guess from a file's extension (`Northlight (2024).mkv`) or isn't known at all: that says nothing to hold a file to. A source guessed from a resolution (`1080p`, read as HDTV-1080p) is judged, as the grab judged it.

Each reason is a sentence ("42.4 GB, which your “Size: over 10 GB” format scores -10000"; "Remux-2160p, above anything HD-1080p takes"), with sizes in the decimal units the pages show (`decision.ShownBytes`); a format's reason carries its id. The check applies the title's time-boxed override. The verdicts are kept in `misfit_files` (one row per file that doesn't fit; it goes with the file) by the job that scores the files again ("Score and check files", `rescore_files`): after a format, a profile, a quality size changes, a bulk move to another profile and a refresh of every title's metadata, and once after the upgrade; a title's own change (its profile, override or refresh) checks its files alone. Each write applies only while the file is still the one the pass read (same id, path and size), so a file replaced or deleted during a pass is left to its import. A file the owner keeps (Import anyway) keeps its row while it fits, with no reasons, so it is still kept if they come back. Films and Series filter on it (`GET /films?fit=misfit`, `misfits` counts; `misfitEpisodes` on series), and a file's `fit` says why; all of it is the owner's and admins' (the household sees none of it, as it sees no scores). Corpus: `testdata/decision/fit.jsonl`.

**Replace with a copy that fits.** Over a file that doesn't fit, the upgrade rule is no measure (a 42 GB upscaled "2160p" ranks above the real 1080p BluRay that fits), so a replace search (`Context.Replace`) takes the best release that fits over it, a lower quality too when a person says so. Only the title page's Replace sets it, after checking the file still doesn't fit and isn't kept; normal, RSS and held searches never do, so a downgrade only ever happens over a file that breaks its profile, by hand. Its cutoff, the upgrade rule and the delay don't apply; every other rule does, and:
- a copy must fit with 5% to spare (`replace_no_spare`), so it isn't flagged once it lands, and must say its size;
- by default a copy stays at the file's own resolution (`lower_than_file`). Allowing a lower quality goes one step down only: the next resolution under the file's its profile takes (`decision.LowerFloor`: 2160p to 1080p, never a DVD), and the dialog says so in words before you choose. Over episode files each file has its own floor, and a release is held to the highest among the files it replaces (an episode's dialog shows its own file's). A file of no known resolution (Unknown, a CAM) has no step down;
- a smaller copy goes ahead while upgrades are paused for disk space, and a profile with upgrades off still lets a file that breaks it be replaced;
- for a series a release replaces only whole files that don't fit (an E03-E04 file only with a release covering both; a season pack only when all its episodes' files don't fit or are missing), never an episode whose file fits. The season's Replace lists every release for the season, and marks a pack as a copy only then.

A file a person keeps as it is (Keep this file, `POST /fit/keep`; Import anyway; a release grabbed by hand despite the same reasons; files added from Found on disk, whether they fit then or not) counts as one that fits: it is never replaced. While it doesn't fit (what its page shows as kept) it meets its cutoff and the upgrade rule takes nothing over it (`ExistingFile.Kept`, read by `library.Existing` wherever a library file is judged): the upgrade search doesn't list it, and a search, RSS or a held release refuses every release over it in words ("You keep your Bluray-1080p as it is"). A copy grabbed for it before they chose to keep it waits in Needs you (`kept_file`) rather than going in: only Replace anyway on that card takes it over the kept file, never an answer on another card for the same download. A kept file that fits now is judged as any file is, and is kept again should it stop fitting. Corpus: `testdata/decision/kept.jsonl`.

The decisions say so (`replace`). The Replace dialog searches (`GET /films/{id}/releases?replace=true[&lower=true]`, or the series' with an episode or a season) and grabs one (`POST …/releases/grab` with `replace`): its results are kept apart from the ordinary search's, and the grab checks again that the files are the ones the search judged, under the same lower choice, and still don't fit. The importer takes the copy over the file, lower quality or not, only while that file still doesn't fit and isn't kept (checked again as the import begins), and the copy itself must fit (§9). The old file goes to the recycle bin as an upgrade's does, and `fit_replaced` keeps the record ("Replaced on 6 Dec, from …"), which outlives the file and never passes to another file that is given its id.

The Needs you card (Settings · Autopilot, **Files that don't fit**: Off or Ask me, default Ask me) only tells: it names the files that don't fit and aren't kept, links to the Films "Doesn't fit" filter, and Not now keeps them off it. Its rounds read the verdicts and search for nothing. Replacing many at once, and by itself, is planned for a later release, once the check has run on real libraries. Corpus: `testdata/decision/replace.jsonl`.

## 4. Custom formats
- Each format has `specifications[]`:
  - `ReleaseTitle` (regex)
  - `ReleaseGroup` (regex)
  - `Source`, `Resolution`, `QualityModifier`
  - `Language`, `Edition` (regex)
  - `IndexerFlag`, `Size` (min/max GB)
  - `ReleaseFlag` (StayArrwhile's own, v0.4.5): what the parser reads from the name, `upscaled` or `interpolated`
  
  Each spec has `negate` and `required` flags.
- **Match rule:** every required spec must match, and at least one non-required spec in each spec *type* group must match. This mirrors Sonarr/Radarr.
- **Score** is the sum of the profile's scores for every matched format.
- **Default formats** (`decision.DefaultVideoFormats`, TRaSH's names): x265 (HD), HDR, DV, Size: over 10 GB and, from v0.4.5, **Upscaled** and **Interpolated**. Those two hold one condition each of StayArrwhile's own kind, `ReleaseFlagSpecification` (value `upscaled` or `interpolated`): the parser's flag for the release, read for the item's kind, rather than a copy of its patterns, so a better reading reaches every install with the code, and the title page and the score agree. A format imported from Radarr or the TRaSH guides keeps its own conditions. Every default profile scores Upscaled −10000, and every default film profile Interpolated (the series ones don't), below their minimum of 0, so such a release is never grabbed, nor taken as an upgrade over a true copy; a file already in the library scores −10000 too and shows under Doesn't fit. The refusal names the format and, for these two, how to take such a release ("set Interpolated to 0 in Profiles"). Migration 00041 gave installs from before v0.4.5 the same: the formats (or their own of those names), −10000 for Upscaled in every film and series profile, and for Interpolated in every film profile (one a film uses, whatever its kind, or one of kind film that no series uses and that is neither the series default nor a default series profile by name), keeping any score a profile already had for the format; a one-time Needs you notice that names the profiles; and their files scored again. Conditions read at most the first 1,024 characters of a name. Corpus: `testdata/parser/upscaled.jsonl`, `testdata/decision/upscaled.jsonl`, `testdata/decision/interpolated.jsonl`.
- **Import/export** uses the TRaSH-compatible JSON shape, so Recyclarr can sync through the compat API (`/api/v3/customformat`, `/api/v3/qualityprofile`).
- The Profiles screen's **score preview** calls `POST /api/v1/profiles/{id}/preview {title}`. It returns the tokens, each matched format with its score, the total, and the verdict.

## 5. Specs (rejection reasons)
Each spec returns `accept` or `reject(code, message, permanent bool)`.

**Permanent rejections** (never fixed by waiting):
- unknown item / couldn't match title
- can't tell which (`ambiguous_item`): an album name whose year could be this album's or one of the artist's same-titled albums' (Peter Gabriel's four "Peter Gabriel"s). An album's own year is that album's; a reissue or remaster year goes to the album with a MusicBrainz release that year, and when several do, or none, it's never grabbed by itself, but Override still takes it (items 125 R1-6, 158 Q-4)
  - and a film name with no year, when the library holds another film of that title, TMDB knows one, or TMDB can't be asked (a remake: "Dune.2160p…"). The indexer's TMDB or IMDb id settles it either way. With no TMDB key there is no TMDB to ask, so only the library's films count. Override takes it, and the import then takes it for the film it was grabbed for, without asking again.
- quality not allowed in profile
- not an upgrade over the existing file / cutoff already met
- size outside limits (per runtime). A film or episode whose runtime isn't known yet (TMDB has none for a title just announced) is judged over the runtimes it likely has: the minimum on the shortest (a film 30 minutes, an episode 5), the maximum on the longest (a film 180, an episode 120), and the reason says so. It once had no size limits at all.
- size unknown (`size_unknown`), for a film or episode release under a profile that limits size: a minimum or maximum for its quality, or a size format it scores (either way: "not over 10 GB" at +100 would reward a size nobody knows). Its size can't be checked: a size condition can't be judged either way on it (neither "over 10 GB" nor "not over 10 GB" matches), and the limits and the free-space floor skip it, so a release of unknown size once passed every size rule, and one refused at 200 GB was taken at "0" over a good file. A size is unknown when the indexer gives none, when a Cardigann definition fills it from a stand-in rather than the page ("512 MB" for every release), and when a film or episode release reads under 1 MB, which is a misreading (every one seen was tens of bytes; a real 7-minute cartoon episode is 60 MB), by whatever path it came. The indexer's log says once when a film or episode's size couldn't be read, with the site's own words and whether it was misread, a stand-in or missing. With no size rule it passes, as in Radarr; music isn't judged here. The reason says the release can still be grabbed by hand, and Override takes it.
- CF score below minimum, or a required format missing
- unwanted language (`wrong_language`), judged on what the release names (item 174):
  - It names the wanted language: it passes.
  - It names no language: it passes when the wanted language is plausible. That is the title's original language, or one TMDB says it is spoken in, or English while TMDB hasn't said what it is spoken in (scene convention: English releases rarely name their language).
  - It carries the original audio (a German DL): it passes when the wanted language is the original one or one the title is spoken in.
  - The reason says what is known, never a guess as a fact: "Names no language, and Tidehouse is in Korean; profile wants English".
  - Custom formats keep Radarr's reading: a release that names no language is in the original language, for Language: Original and the rest.
- blocklisted
- sample / passworded / hardcoded subs (if blocked)
- season pack when individual episodes are wanted and the rule says no
- wrong edition for film (when set)

**Temporary rejections** (may change later):
- already in queue
- delay profile pending
- indexer disabled or rate-limited
- usenet retention exceeded
- torrent seeders below minimum: the highest of the profile's `minSeeders`, the indexer's and Media management's (v0.2.1). Usenet is exempt. It is temporary, so a manual search lists the release with the reason and Override still grabs it.
- release before availability (cinema-only films)
- free space below floor
- upgrades paused while the disk fills up (F18, v0.4.3): a release that would replace the title's file, while the disk-aware stage pauses upgrades. Titles with no file are still grabbed.

## 6. Ranking accepted releases
Sort by:
0. a release that passes on its own before one only the profile's fallback lets in (F16)
1. quality rank
   - while the disk fills up (F18), a much smaller release of the same quality first: sizes on a log scale, each step half again the one below, a pack by its size per episode
2. CF score
3. revision (proper or repack first)
4. delay-profile preferred protocol
5. indexer priority
6. for torrents: seeders (log scale); for usenet: newer age
7. size closest to "preferred" MB/min

The top one is grabbed. Ties are broken by publish date.

## 7. Delay profiles and pending releases
- If the best accepted release is younger than its protocol delay (e.g. torrent 60 min), store it in `pending_releases`.
- Re-evaluate whenever a new candidate arrives. Grab when the delay expires or a bypass applies (highest quality, or CF score above threshold).

## 8. Search strategies
- **Films:** by TMDB/IMDb id where the indexer supports it (`t=movie&imdbid=`), with title + year as fallback.
- **Episodes:**
  - Use a season search when ≥50% of the season is missing; otherwise episode searches.
  - **Pack fallback (v0.2.5):** when a season search grabs or holds no pack for some of the episodes it was for (every pack rejected, for example "cutoff already met" because other episodes on disk are at the cutoff; none acceptable; or nothing found), search those episodes one by one in the same run and decide them together. The best singles that don't overlap are grabbed; delay profiles and pending releases apply as usual. No fallback for a series that waits for season packs ("prefer"), or when the season search couldn't ask any indexer.
  - Daily shows search by date; anime by absolute number plus the scene title.
- **Music:** `t=music&artist=&album=`, with a fallback query.
- **An album's edition (v0.4.1, field notes item 93):** an album is wanted, searched and imported against one edition (MusicBrainz release). With no files on disk, StayArrwhile picks it by MusicBrainz's numbers: official, the household's country or worldwide, digital or CD, the standard edition, the most common track count, the original date. Once files are on disk, it's the edition they complete with the most tracks (an import switches to it too). A refresh never moves a complete album to an edition with tracks it lacks: only the owner's pick does, and a pinned edition's missing tracks stay wanted. An unpinned album whose files complete any edition counts as on disk at that quality, so a release of the same quality is "cutoff already met" or "not an upgrade", never a grab, and the missing search puts it back on that edition without searching.
- **Films and albums** are one search for one item, so they have no fallback to make.
- **Multiple indexers:** queries run in parallel and respect rate limits. Each request gets the search timeout (default 20 s) to answer, counted from when it is sent: waiting for the per-indexer limiter doesn't count. One indexer's whole search has 2 × the timeout + 10 s. A request that got no answer on a kept-alive connection idle for 15 s or more is tried once on a new connection.
- **Back-off (v0.2.5):** a failed query or RSS read (timeout, 5xx, network error, browser-check trouble) marks the indexer "failing" with the error, and it is still searched. The **third failure in a row** rests it for 5 min, then 15, 45 … up to 24 h; any success resets the count. A 429 (or a 503 with Retry-After), a refused key or sign-in, and a captcha rest it at once. A failed grab rests it at once. A request the limiter would hold past the search is never sent and isn't counted against the indexer.
- **Gaps are said, and searched again (v0.2.5):** when an automatic search couldn't ask an indexer (resting, rate-limited, at its hourly limit) or one failed, and nothing was grabbed, the result and the item's search note say "searched 1 of 3 indexers · LimeTorrents resting until 17:33 · searching again at 17:34", and the item (or the series' still-missing episodes) is searched again once those indexers can be asked. Those retries run after any other search job, and at most 25 wait at once; beyond that the note promises no time and the next missing search covers it.

## 9. Completed downloads → import
1. A client reports completion → match `downloads.download_id` → resolve the path through remote path mappings.
2. Find candidate files. Skip samples (size threshold plus a name token) and extras unless enabled.
3. Re-parse each file name and confirm it matches the expected item. A mismatch means **import blocked**, shown on the "Needs you" card with choices.
4. Check the upgrade still applies against the current file, and that the file fits its profile (`decision.CheckFit` on its real size, §3), first imports too. The file is read with what the grab knew: the release's name, its languages as the grab read them (the title masked, an episode's after its numbering) and the indexer's, with any the file's own name adds (it is kept with the same languages), and the release's indexer flags (the library's check has no flags: they aren't stored with the file). Its quality is judged when the grab judged it or the file's own name states it. A size reason has the file's own length read first (ffprobe, within the bounds above), and a quality the grab took isn't held against it (a time-boxed override that ran out meanwhile). A file that doesn't fit is held (`doesnt_fit`): **Block and search again** keeps the release from coming back, **Import anyway** on that card takes it and keeps it as it is (Import anyway on another card leads to this one. A person's answers belong to the download: every later try of its import has them, Try again's, the autopilot's and one queued again after a restart alike, so no answered card comes back. Each settles its own card's check and nothing else: Import anyway here lets in the files this card named, not a file left out as not an upgrade, and the audio check still runs after it; an audio hold then waits for them as a card, even with imports on Automatic. Replace without keeping the old file, on the recycle card, holds for the later tries too). A release a person grabbed by hand over the same formats goes in, kept, when the file is the size the release said (a pack goes by its videos all told against the size it was listed at: one that adds up was seen, every file of it, and a download whose only file holds fewer episodes than the grab counted wasn't). So does one kept downloading on the size check's card (below), at the size it was kept. (Keep downloading records each of its misfits as a refusal taken, with the real size and the formats it matched then.) In a season pack, the episodes that fit go in and one that doesn't is left out, with why, in the history.
5. Hardlink, copy or move it; rename from the template; set permissions.
6. Write `media_files` + `history`; move the old file to the recycle bin.
7. Publish events → subtitle search, media-server refresh (Jellyfin + Plex), request → available, notifications.
8. Failure → `history.failed` + blocklist (optional) + automatic re-search.

**Before it finishes: the real size (v0.4.5).** A grab is judged on the size the indexer's page gives, and a page can give the wrong one (a "44.4 GB" cell read as 44 bytes let releases a profile turns down through). As soon as the download client reports a download's total size, and it isn't the size the release was grabbed on, the release is judged again at that size with the fit check (`decision.CheckFit`, the one imports use): a film whole, a series' release per episode (its size divided among the episodes it holds, each held to one episode's runtime). Only what the real size brings counts. A misfit the profile, as it is today, finds at the size the release was grabbed on too is the profile's, not the size's (a profile edited since, formats added on upgrading), and is left to the import, unless the real size makes it worse (a lower score, a format scored down it didn't match, more than 5% further over a size limit) or the owner took it by hand at that size and the real size is more than 5% bigger. Any other misfit is new unless the owner took it at no worse a size, score or formats (`decision.OwnerAccepted`). A refusal the owner took is kept with the real size only while it still covers it, so the import asks about one it doesn't (a format added since included). A download grabbed before the check first ran on the install (the queue on upgrade day: by its grab time, or its id at or under the newest download's then) is asked about, never removed by Automatic. Worse or not is judged at the kindest size within 5%, as the fit check scores, and the size a refusal was taken at bounds only the kinds a size can change (a size limit, a format score), not a quality. The real size, formats and score are kept with the release, so the queue and the import go by them and each size is judged once. The autopilot's **Sizes the indexer got wrong** area (Off / Ask me / Automatic, default Automatic) then stops one the profile refuses before it downloads: Automatic removes it from the client with its data, blocklists the release on every indexer and searches again (it is the owner's own profile refusing it); after three of one title in 30 days (a site misreading every size), for a private tracker's torrent when Stuck downloads leaves those alone, for a release the owner chose (any grab by hand, or Keep downloading: marked on the stored release, `ownerChose`, and never cleared), or while a card about the download waits, it asks instead: Automatic removes only what StayArrwhile grabbed by itself. Ask me pauses it and raises a card, *Remove and search again* / *Keep downloading*; the VPN guard doesn't start a download the card waits on, and one kept while the VPN is down starts once it is back. A card whose download fits its profile at a later size (every misfit there one the owner took) is closed and the download started again; one still refused at a later size keeps its card. Keep records each misfit with the release as a refusal the owner took it with ("Kept by you at its real size: …", with the real size, score and formats), as a grab by hand over a refusal does, so neither this check nor the import asks again unless the size grows or the score drops. A refusal taken at the grab that the real size outgrows is dropped when the real size is kept, so the import asks about it. Off leaves it to the import. History calls it *Refused*.

## 10. Storm warnings (forecast rules, `internal/forecast`)
Rules run after each metadata refresh and every hour. Each produces `{severity, item, title, explanation, primaryFix, secondaryFix}`.

| Rule | Example | Fix |
|---|---|---|
| Profile needs a quality unlikely on release day (4K on digital day one) | Halcyon Road | "Allow 1080p first, upgrade later" (a temporary profile override) |
| Season pack preferred while the season is airing weekly | Eleven Bells S4 | "Take episodes, swap to pack at season end" |
| Disk below the floor after monitored releases are grabbed | /media 1.8 TB → forecast | "Review large files" |
| Indexer coverage gap (all indexers for a protocol down) | — | "Open indexers" |
| Unreleased digitally but monitored with no availability date | Fathom | "Set minimum availability" |
