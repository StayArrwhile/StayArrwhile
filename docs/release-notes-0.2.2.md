# StayArrwhile v0.2.2 (pre-release)

v0.2.2 makes the **Overview more cinematic** (F3): the latest arrivals fill the hero, a **harbour board** shows everything in transit, **This week** counts what came in, and the Overview's accent takes its **colour from the latest poster**. Scheduled backups can now be **copied off-site** to a second folder, such as the NAS share (F21). An artist whose MusicBrainz refresh is waiting to try again now says so, instead of looking empty (item 22).

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.2.1](release-notes-0.2.1.md), [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

## A more cinematic Overview (F3)

- **Docked.** While nothing is downloading, the hero behind the headline shows the backdrops of the last 5–8 films and series that arrived. They cross-fade every 10 seconds with a slow pan and zoom. A caption under the headline reads, for example, "● Docked · 2 h ago · The Odyssey (2026) · 2160p", with **Play in Plex** and the dots and Pause from the Films banner.
  - The headline and the pressure dial (or the household's Today panel) stay as they were.
  - Hovering over the caption or focusing it holds the slide.
  - With reduced motion (the system setting, or "Animate dials and rails" off) it shows one still image.
  - While something downloads, the hero stays "Now arriving" with its progress, as before.
- **The harbour board** replaces the Downloading rail. It's a table of everything in transit, in the sea words the owner chose:
  - **▲ Delayed**: stalled or blocked. The owner sees why, with "Needs you ›" to Activity.
  - **◐ At sea**: downloading, with the percentage.
  - **◑ Unloading**: importing, with the copy's progress.
  - **● Docked**: on disk in the last 24 hours, with the time.

  The words and numbers sit on split-flap tiles that flip only the letters that change. Nothing flips with reduced motion, and screen readers hear plain words. On a phone the details fold under each title.
- **This week:** four counters (films, episodes, albums and GB imported in the last 7 days), each with the change from the 7 days before, for example "▲ 4 more than last week".
- **Colour from the latest arrival:** the Overview's accent follows the newest film or series poster.
  - The colour is worked out once per poster and kept readable at 4.5:1 or better whatever the poster. Status colours never change.
  - Switch it off under Settings · General · Interface · **Colour from the latest arrival**. It's on by default and works with any accent you picked.
- **For the household:** all of this shows in viewer mode, and to members whose page access includes the Overview (v0.2.1). A delayed title says "Held up · being looked at", with no reason and no link to Activity. The weekly numbers count only what the account may see, and kids accounts keep their certification limit.

## Off-site backup copies (F21)

- **System · Backups · Off-site copies:** choose **Off** or **Automatic**, a folder and how many copies to keep. The folder is as StayArrwhile sees it, inside a mounted share, for example `/media/_backups/stayarrwhile`.
  - When you save, the folder is created if missing and checked by writing (and removing) a small file.
  - A path that isn't full, or a folder whose name starts with a dot, is refused in words. NAS shares often hide or refuse dot names, so StayArrwhile never writes any there.
- **After each scheduled backup, and after Back up now**, a copy goes there. The newest N of each kind are kept.
  - **Only StayArrwhile's own backup files are ever removed** from that folder, matched by their exact name. Your other files, other apps' backups and sub-folders are never touched.
  - Copies are written under a temporary name first, then renamed, so a half-written copy never looks like a backup.
- **If a copy fails**, for example because the share isn't mounted, the backup itself still succeeds in the config folder. System shows "▲ the last copy failed" with the reason, and **Health warns** with what to check.
- **Restoring from there:** the panel lists the copies in the off-site folder. **Bring back to restore** checks one and copies it into the backups list as Uploaded, where it restores as usual, with a safety backup first. The off-site file is only read. Only the owner brings backups back.

## Fixed

- **Item 22:** while MusicBrainz is busy and an artist's refresh waits to try again, the artist page used to say it wasn't refreshing and show "0 of 0 released tracks", so the artist looked finished and empty. A refresh that is queued, running or waiting to retry now counts as refreshing, and the page says "MusicBrainz is busy, trying again in 60 s." The albums arrive on the next try, as before.
- **A disk scan that finds many missing files** (a share that dropped, say) used to send one event per file. Every open page then reloaded System's health once per file, so with thousands of files the browser ran out of connections, and each file was also a notification. The scan now says it once: "N files are missing from disk, for example …".
- **Seerr requests carried by the import could be lost** when another import job kept the database busy for more than 5 seconds. The request was marked skipped and never came in. Now it waits for the next request sync, 30 seconds later, and comes in then. This was the cause of a test that failed now and then (item 26).
- **Activity now always says when qBittorrent is still moving a finished download's files** ("Keep incomplete torrents in"): "moving the finished files to its save folder; the import starts once they're there". Before, the note could be missing until the import started, so a busy server said nothing during the move (item 27).
- **A blocked import, a claimed import or a removed download could be undone** by a download-client poll running at the same moment. The poll wrote "downloading", "completed" or "failed" back over it, so a Needs-you card could vanish, an import could be queued twice, or a removed download could be searched again. Status changes are now compare-and-set: a poll only writes if nothing changed since it looked (item 28).

## Upgrading from v0.2.1

- **One migration (00014)** adds a small table for poster colours. Nothing else in the database changes. A pre-update backup is taken first, as always.
- **Nothing to do:** the cinematic Overview appears by itself, and the poster colour is worked out in the background the first time the Overview is opened after an arrival. Off-site copies stay **Off** until you choose a folder.
- **The owner's next step (optional):** System · Backups · Off-site copies → **Automatic**, with a folder on the NAS share, for example `/media/_backups/stayarrwhile`.
