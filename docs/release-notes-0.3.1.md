# StayArrwhile v0.3.1 (pre-release)

v0.3.1 is a **quick back-end patch** right after v0.3.0, from what the owner saw on their own server on 26 Nov: the NAS bin filling with empty test files, subtitle syncs working the server hard, a film search failing on "409 Conflict", an indexer resting for hours, and no way to add EXT (ext.to). These are field notes items 58, 59, 60, 61 and 63. The new look from v0.3.0 is unchanged; a few small controls were added where these fixes needed them.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.3.0](release-notes-0.3.0.md) notes and those before still apply in full.

## Fixed: health checks no longer fill the NAS bin (item 61)

- **Before:** every 5 minutes the health checks wrote and deleted a small test file in each root folder and the recycle bin, and made and deleted a hard-link test file too. Over the network share each delete went into the NAS's own bin: about 2,900 empty `stayarrwhile-write-test-*` and `stayarrwhile-link-test-*` files a day (12,384 when the owner looked). The disk scan, the pages that list root folders and the Radarr and Sonarr `rootfolder` answers wrote test files as well.
- **Now:** the routine check only **reads**: is the folder there, how much space is free, and do its permissions let StayArrwhile write. The write and hard-link test runs only when it's needed:
  - when you save a root folder or the recycle bin;
  - once after StayArrwhile starts;
  - after a check failed (the next good check makes sure);
  - when the share is mounted differently (another device).
- The hard-link result is remembered per disk or share, since it doesn't change. Pages, the disk scan and the Radarr and Sonarr answers never write a test file now.
- A test runs 24 hours of health checks on a fake clock, with the pages and a request app asking every hour, and checks that **no** test file is created.
- **The files already in the NAS bin** are all empty test files, safe to empty.
- **About the bin's size:** a NAS with its own bin keeps everything StayArrwhile deletes a second time: old files moved aside by upgrades, downloads removed after import, and StayArrwhile's own `_recycle` when it's emptied. Health's recycle-bin warning now says so, and suggests excluding that folder from the NAS bin, or keeping files in `_recycle` for fewer days.

## Fixed: an indexer no longer rests for hours (item 60)

- **Before:** after three failures in a row an indexer rested, and each further failure tripled the rest (5 minutes, 15, 45, then hours, up to a day). It was only tried again when the rest ended, so a site back after 20 minutes still sat out until 17:57.
- **Now:**
  - **A plain error rests 3 hours at most.** Rate limits keep the wait the site asked for, and a refused key, sign-in or captcha keeps its own longer rest, since those need you.
  - **During a rest longer than 30 minutes, the indexer gets one light test every 30 minutes**, and the first one that works ends the rest. A rate-limited indexer is never tested during its rest.
  - **"Resting until 17:57" with Try now.** The Indexers status says "Resting until 17:57", with a **Try now** button beside it that lifts the rest and tests the site at once. System's health check says "▲ resting until 17:57", that it's tested every 30 minutes meanwhile, and has Try now too.

## Fixed: "qBittorrent answered 409 Conflict" (item 59)

- **Before:** when the release was already in qBittorrent (added earlier by hand, or by the old Radarr), qBittorrent answered "409 Conflict", and the search failed and tried again, five times, which could never work.
- **Now:** StayArrwhile looks the torrent up in qBittorrent by its info hash:
  - **in StayArrwhile's own category,** it takes the torrent on: it shows in Activity and imports as usual;
  - **in another category** (or none), the search stops at once, without retrying, and says so in plain words: which category it's in, that StayArrwhile follows only its own, and what to do (move it to StayArrwhile's category in qBittorrent, or remove it there and search again). Picking the release by hand says the same. qBittorrent itself isn't marked as failing.

## Changed: subtitle syncing is gentle on the server (item 58)

- **Before:** each sync read a film's whole audio from the NAS at full speed, decoding every channel, and two ran side by side. Nine syncs started by hand kept the server busy alongside Plex for a long time.
- **Now:**
  - **One at a time.** Every sync, whether you pressed "Try the sync again" or it follows a download, waits for the one before it.
  - **Less work each.** Only the first audio track is read, in mono at 8 kHz (all the sync tool listens to), into a small temporary file. ffmpeg and alass run at the lowest CPU and disk priority, so Plex and everything else come first.
  - **Activity shows the syncs:** the one running with about how long is left, each one waiting with how long it's likely to take, and the total. **Cancel all** stops them all. The times learn from the last syncs.
- **New: Background work, Gentle or Normal,** beside the resource dials on System.
  - **Gentle** (the default) reads a film's audio at a steady pace (15 times real time: a two-hour film in about eight minutes) and makes disk scans rest as long as they read, so the NAS and Plex keep most of their time.
  - **Normal** reads at full speed. Syncs still run one at a time, at low priority.
  - StayArrwhile can't reliably tell from inside its container whether Plex runs on the same machine, so Gentle is the default for everyone.

## New: EXT (ext.to) can be added (item 63)

- **Before:** there was no recipe for EXT. Neither Prowlarr's nor Jackett's definitions have one (checked again on 26 Nov), and the similarly named ExtraTorrent is a different site.
- **Now:** StayArrwhile ships its own EXT definition, kept apart from the 558 from Prowlarr, so there are **559** built-in sites. It searches EXT's results page and reads the title, size, seeders, leechers, age and category, and grabs by magnet link.
- **EXT is behind Cloudflare's browser challenge, so it needs FlareSolverr.** In Add indexer, the site list says "EXT · public · needs FlareSolverr", and picking it ticks FlareSolverr and points to where its address is set.
- **Worth knowing:** the page layout comes from the page EXT published itself on GitHub. The live site couldn't be read from here because of the challenge, so if EXT has changed its pages since, the first Test may fail; the definition then needs adjusting. Start FlareSolverr first.

## Upgrading

- No database change (the schema stays 15). Upgrade with the bundle's `install.cmd`, as before.
- Background work starts as Gentle. Change it on System, beside the dials.
- To add EXT: start FlareSolverr and set its address under The bridge · Indexers · Indexer settings, then Add indexer · Cardigann definition · EXT.
