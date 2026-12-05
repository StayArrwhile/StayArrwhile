# StayArrwhile v0.2.3 (pre-release)

v0.2.3 is a **hardening release**. It adds no features. v0.2.2's release checks failed three times in a row, each time on a different test that only fails when the machine is busy, and two of those turned out to be real bugs. So this release went looking for the rest: every place where two things happening at the same moment could undo each other. It fixes what it found, and adds the tools to catch the next one before a release: a stress run, a stricter CI, and one command that cuts a release.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.2.2](release-notes-0.2.2.md), [v0.2.1](release-notes-0.2.1.md), [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

Every fix below has a test that failed on v0.2.2, unless it says otherwise. The full audit, with where each one was in the code, is in [hardening-0.2.3.md](hardening-0.2.3.md).

## Fixed: downloads and imports

- **A download you removed could be marked failed and searched again.** Remove took the torrent out of qBittorrent first and marked the download removed afterwards. A check of the client in between saw a download that had "disappeared", recorded a failure and started a new search. The download is now marked removed first.
- **The same download could be imported twice at once.** "Try again", "Import anyway" and the automatic import are separate jobs, and the second could start while the first was still placing files. Only one import can now hold a download.
- **A download could be left "importing" for good** if the import was cancelled, or crashed. It now goes back to waiting, with the reason shown, and an import interrupted by a restart is queued again at the next start.
- **Removing a download while it was being imported was undone** when the import finished: it came back as imported or blocked. It now stays removed. An import that was already placing files still finishes, and the film keeps its file.
- **"Try again" pressed while an import had just started** reset the download and queued a second import. It now answers "Already being imported".
- **"Remove after import" could ask qBittorrent to remove the same torrent twice.** It now takes turns.

## Fixed: searching and grabbing

- **Two downloads for one film.** An RSS sync and a search for the same title, running at the same moment, could both see an empty queue and each grab a release. In the test, two different 1080p releases of one film were both sent to the client. Searching and grabbing now take turns per film, series and album, so the second search sees the first one's download.
- **Grabbing a release that an automatic search had just grabbed** answered "Couldn't grab the release … Check the download client under Settings · Connections", although nothing was wrong with the client. It now says "Already downloading … See it in Activity."

## Fixed: requests

- **"It's available" could be sent twice** for one request, when an import and the scheduled request check landed together.
- **A request could flip back**: from available to searching, or from undone or declined back to searching.
- **Approve and Decline pressed at the same moment** by two admins could add the title to the library under a request that says declined. The second decision now gets "Already decided".
- **Undo** could leave a request pending for a title that had just started downloading. It is now all-or-nothing.
- **The same request sent twice at the same moment** (a double tap, or the watchlist sync beside the page) was saved twice and counted twice against the quota. In the test, 12 identical requests sent at once saved 10 to 12 rows. Now one is saved and the rest are told "You already asked".

## Fixed: notifications and live updates

- **The same notification could be sent twice** when "send the digest now" ran beside the normal delivery.
- **The weekly digest could undo a settings change** made while it was being put together (quiet hours switched off came back on).
- **Work could be skipped when a lot happened at once.** Notifications, the Plex and Jellyfin refresh after an import, request updates and the subtitle search after an import each listened for events through a small buffer. A burst bigger than the buffer, while one of them was waiting on a slow service, was dropped. In the test, 200 imports landed while Plex was slow to answer, and only 65 folders were refreshed. Now none are lost.
- **A browser tab that fell behind** kept showing old state. It is now told once to refresh what it shows, as it already does after reconnecting. If events are ever dropped, the log says so.

## Fixed: schedules, jobs and indexers

- **A scheduled job could silently stop running until the next restart.** If a job finished while something else kept the database busy for more than 5 seconds (a long import, say), its result couldn't be saved and it stayed "running" for good. StayArrwhile doesn't queue a job that is already running, so that job never ran again: if it was the RSS sync, RSS stopped. The result is now saved as soon as the database is free. If a schedule on your install ever seemed to stop until you restarted, this may have been why.
- **"Run now" could make a schedule fire twice**, by putting back a run time the scheduler had just moved on.
- **A changed interval could be ignored for one cycle** when it was saved just as the schedule ran.
- **Cancel on a job that had only just started** answered "already finished", and the job ran to the end. It is now cancelled.
- **"Clear back-off" on an indexer** could be undone by a failed call being recorded at the same moment. (No test: the gap can't be reached from one.)

## Fixed: MusicBrainz was sometimes asked too quickly

StayArrwhile sends MusicBrainz one request a second. It counted the second from when a request **left**, and a request can be slow to arrive: the first one on a new connection takes a few tenths of a second longer than the next. MusicBrainz could then see two requests about 0.6 s apart and answer "busy", which costs a back-off. It may be part of why MusicBrainz answered "busy" in item 22; that part isn't proven.

The second is now counted from when the previous **answer came back**, so MusicBrainz never sees two closer than a second. Adding an artist with many albums is slightly slower for it: about 1.1 to 1.3 s a request instead of 1.0.

This was also the one flaky test the stress run found (three tests, one cause).

## For releases

- **A stress run** (`tools\stress\run.ps1`, or `make stress`): the whole test suite, many times, under the race detector, in a new shuffled order each time, on a deliberately starved CPU. It saves each failure with the seed that repeats it. It runs on demand, not in every CI run.
- **CI is stricter.** The race-detector step now runs the tests in a shuffled order, and runs the packages where things happen concurrently a second time, twice over.
- **One release command** (`tools\release.ps1 -Version v0.2.3`). It refuses unless everything is committed, pushed and green for exactly that commit, scans the new commits for the owner's keys without printing them, tags, builds the image and the bundle from a clean checkout of the tag, smoke-tests the image, tests a fresh install and an upgrade from the previous release under throwaway names, pushes the tag, prints the zip's size and SHA-256, and removes everything else it made. `-Rehearse` does all of it except the push and keeps nothing. It never touches the real install, the share, the old *arr apps or the update gist. v0.2.3 was cut with it.

## Upgrading from v0.2.2

- **No migration.** The database doesn't change. A pre-update backup is still taken first, as always.
- **Nothing to do.** Two things you may notice:
  - Activity answers "Already being imported" if you press Try again on a download that is being imported right now.
  - MusicBrainz lookups are a little slower, as above.
