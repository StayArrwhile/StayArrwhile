# v0.2.3 · Release hardening

v0.2.2's CI failed three times in a row at tag time, each time on a different timing-sensitive test (field notes 26–28). v0.2.3 exists to find that kind of problem before a tag: a stress harness, an audit of every place where background work reads a status and writes it back later, and fixes for what they turn up.

This file is the report, in two parts:

- **Stage 1 (sections 1 to 6): the findings**, written on v0.2.2's code before its last fix (eec02d8), with nothing in the product changed. They are kept as found, so the line numbers are that commit's.
- **Stage 2 (section 7): what was done about each one** in v0.2.3, the stress proof, the CI changes and what is still unverified. Start there for the outcome.

## 1. The stress harness

`tools/stress` runs the Go tests many times under the race detector, in a new shuffled order each time, with busy loops alongside to starve the tests of CPU. For each failure it saves the test's name, the shuffle seed, the full output and the command that repeats it.

It runs in its own image (`deploy/stress.Dockerfile`: Go, ffmpeg and alass, as in CI, without Node or the browsers), so the container can be given a CPU limit. It only ever runs `go test`; nothing real is contacted.

**On Windows (no make):**

```powershell
tools\stress\run.ps1                                  # whole suite, 10 times, 4 CPUs, 4 busy loops
tools\stress\run.ps1 -Cpus 2 -- -n 30 -load 4 -pkgs ./internal/downloads,./internal/jobs
tools\stress\run.ps1 -- -n 20 -pkgs ./internal/app -run TestImportWaitsForTheMove
```

**With make:**

```sh
make stress                                            # the same defaults
make stress STRESS_CPUS=2 STRESS_ARGS="-n 30 -load 4 -pkgs ./internal/jobs"
```

**Flags** (everything after `--`, or `STRESS_ARGS`):

| Flag | Default | Meaning |
|---|---|---|
| `-n` | 10 | Iterations. Each one is a full `go test` run with a new seed. |
| `-pkgs` | `./...` | Packages, separated by commas. |
| `-run` | | Only tests matching this pattern. |
| `-load` | 0 | Busy loops running alongside. |
| `-timeout` | 30m | `go test -timeout` for each iteration. |
| `-seed` | | The first iteration's shuffle seed, to repeat a failure. |
| `-count`, `-p`, `-race` | 1, go's, on | Passed to `go test`. |

**Results** land in `.stress/` (not committed):

- `summary.md`: one row per failing test, with how often it failed, whether the race detector fired, the seeds and the output files. It is rewritten after every iteration, so a stopped run keeps its findings.
- `summary.json`: the same, for scripts.
- `failures/iter-NNN-…txt`: one file per failure, starting with the seed and the command to run that test alone.

A package that dies without a failing test (a timeout or a panic) is recorded too, with the output of the tests that were still running.

The harness is on demand. It is not part of `make ci`.

## 2. Stress results

### Stage 1 runs (25 Nov 2026, on eec02d8, before any fix)

All in the stress image, under `-race`, shuffled, with 4 busy loops.

| Run | Packages | CPUs | Iterations finished | Failures |
|---|---|---|---|---|
| full-1 | `./...` | 8 | 2 (42 min; stopped when stage 2 began) | 0 |
| small-1 | downloads, jobs, importer, events, requests, scheduler, notify, mediaserver, indexers, metadata, subtitles, acquire, library | 2 | 15 (25 min) | 2: `TestRateLimitIsGlobal` twice |
| rest-1 | everything except `internal/app` | 2 | 3 (28 min; stopped) | 2: `TestClientAgainstFake`, `TestScanIsReadOnlyAndMatches`, same iteration |
| mb-1 | `internal/metadata/musicbrainz`, `-run TestRateLimitIsGlobal` | 1 | 30 (4 min) | 7 |
| app-1 | `internal/app` | 4 | 0 (stopped 31 min into the first) | no result |

`internal/app`, where all three v0.2.2 failures were, only ran inside full-1's two iterations. That is too few to call it clean: stage 2's proof runs it far more.

### F1. Three tests, one cause: the MusicBrainz client spaces requests by when they leave

- **Tests:** `TestRateLimitIsGlobal` and `TestClientAgainstFake` (`internal/metadata/musicbrainz`), `TestScanIsReadOnlyAndMatches` (`internal/musicscan`).
- **Seen:** "1 requests broke the limit", and a 503 from the fake followed by a back-off and a retry (7 requests where 6 were expected). In `TestScanIsReadOnlyAndMatches` the log shows two requests reaching the fake 965 ms apart (12:59:11.798 and 12:59:12.763); the fake allows 995 ms.
- **Seeds:** 551803992547, 1000070413542 (small-1); 742907171062 (rest-1); 837780398238, 917946987504, 540355125690, 1035821619860, 903854671291, 663085107930, 802227895662 (mb-1).
- **Cause, in the product:** `Client.space` (musicbrainz.go:108) stamps a request's slot when it *starts*, then lets the next one go 1.015 s later. How long a request takes to reach the server varies: on a starved CPU by tens of milliseconds, and on the owner's install by far more, because the first request on a new connection pays for DNS, TCP and TLS before MusicBrainz sees it and the next one, on the same connection, doesn't. So MusicBrainz can see two requests well under a second apart even though they left a second apart. The 15 ms margin (added in phase 8 for the same symptom) only covers a little scheduling noise.
- **Why it matters:** the project's rule is one request a second to MusicBrainz. A 503 costs a back-off, and item 22 was the user-visible result of those.
- **Proposed fix:** one request at a time, and the second starts no sooner than one interval after the previous **answer arrived**. The server then never sees two closer than the interval, whatever the network or the scheduler does. The cost is the round-trip time added to each interval (about 1.1 to 1.3 s a request against the real service, instead of 1.015 s).
- **Test for the fix:** a fake that delays reading the first request (as a TLS handshake would) fails on the old client without needing a starved CPU.

## 3. Status writers that can lose a concurrent update

The pattern behind item 28: code reads a row, does something slow (an HTTP call, an import, a search), then writes the row's status back from what it read. Anything another goroutine wrote in between is lost.

Several things run at once: the download poller, the job pools (3 search, 4 metadata, 2 import, 2 subtitle, 2 system workers), the scheduler, the bus subscribers and every web request. SQLite serialises each statement and each transaction (`BEGIN IMMEDIATE`), so single statements and `DB.Tx` blocks are safe. The gaps are between statements.

**Severity:** High = wrong outcome the owner would see or act on (a download re-grabbed, imported twice, a message sent twice). Medium = wrong state that corrects itself, or needs unlucky timing. Low = cosmetic or very narrow.

### Downloads (`internal/downloads/service.go`, `internal/importer`, `internal/api/handlers_activity.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| D1 | `Poll` → `track` → `UpdateDownloadProgress` (service.go:828, 919, 975) | Item 28. The poll lists the downloads, then asks the client (an HTTP call, so the gap is as long as qBittorrent takes to answer), then writes `status` and `error` for each row from the stale read. A `blocked`, `importing`, `imported`, `removed` or `failed` set in between is overwritten, and `error` is cleared. v0.2.2 is fixing this write; stage 2 checks the fix covers every case below and doesn't repeat it. | High | Compare-and-set: `UPDATE … WHERE id = ? AND status = <the status read>`. Only act (publish, queue the import) when a row changed. |
| D1a | Same write, the `removed` case | A person presses Remove while a poll is waiting on the client. The poll writes `downloading` back, so the removed download returns to the queue. If it was also removed from the client, two minutes later it is marked "disappeared before it finished", written to history, and **searched again**: a new grab the person just said no to. | High | Covered by D1's compare-and-set. Test: hold the fake client's answer, remove, release. |
| D1b | Same write, the `imported` and `blocked` cases | Needs an import job that starts while the row is back at `downloading` (the import job puts a download back when the client is still moving its files; a retry or a "Try again" queued earlier then runs without checking the status, see D3). That job imports and sets `imported` or `blocked`; a poll that read `downloading` before it then writes `completed` and queues another import, for files already in the library. Only one poll runs at a time, so two polls can't do this to each other. | Medium | Covered by D1 and D3 together. |
| D2 | `track` → `fail` when the client no longer lists the download (service.go:939, 995) | `Remove` deletes the torrent from the client first and marks the row `removed` afterwards. A poll in between sees an active download missing from the client and marks it failed, with history, a notification and a new search. `fail` also writes unconditionally, so it can overwrite `removed` or `imported`. | High | `Remove` marks the row first, then removes it from the client. `fail` becomes conditional on the status read (`SetDownloadStatusIf`), and does nothing when no row changed. |
| D3 | `Importer.Import` claims a download (importer.go:128–146) | It reads the download, then sets `importing` whatever the status is now. Two import jobs for one download can run at once: the queue's duplicate guard compares arguments, and "Try again" / "Import anyway" / "Replace" carry different arguments from the automatic import. Both copy files and both write history. It also runs for a download that was removed while the job waited, which then shows up in Activity as blocked ("no video file"). | High | Claim with one statement: `UPDATE downloads SET status = 'importing' WHERE id = ? AND status IN ('completed', 'blocked')`. No row changed means someone else has it, or it is gone: return without importing. |
| D4 | `Importer.Import` records the outcome (importer.go:160, 174) | After an import that can take minutes, `blocked` or `completed` (with the error) is written unconditionally. A Remove pressed during the import is undone: the download comes back as blocked. | Medium | Conditional on `status = 'importing'`. (The `imported` write is inside the import's transaction with the file rows; make it conditional too, and roll back if the download is no longer `importing`.) |
| D5 | `ResolveQueueItem`: Try again, Import anyway, Replace (handlers_activity.go:128–138) | Checks the status, then sets `completed` unconditionally and queues an import. Pressed twice, or pressed while the automatic retry has just started, it resets a download that is `importing`, and D3 lets the second import run beside the first. | Medium | `UPDATE … WHERE status IN ('blocked', 'completed')`; answer 409 "already importing" when no row changed. |
| D6 | `Refresh` → `track` from the import job (service.go:1430–1453) | Passes a copy of the row with `Status` forced to `downloading`, so `track` writes over whatever is there now. With D1's compare-and-set this needs its own expected status (`completed` or `blocked`, as read). | Medium | Pass the status actually read as the expected one. |
| D7 | `AfterImport`, `cleanUp`, `removeImported` → `SetDownloadCleanup` (service.go:1132–1196) | The import job and the poller can both decide to remove the same imported download from the client. The second `Remove` on the client fails or is a no-op and the note may be overwritten. Nothing is lost on disk: the "is the imported file still in the library" check runs each time. | Low | `SetDownloadCleanup … WHERE cleanup = <read>`; skip when no row changed. |

### Grabbing (`internal/acquire`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| G1 | `decide` → `Grab` for films, episodes and albums (acquire.go:222–252, series.go:392, music.go:194) | "Is this already downloading?" (`InQueue` → `ActiveDownloadForItem`) is asked, then the release is sent to the client and recorded. The search pool has three workers, so an RSS sync and a search for the same film (added with "search now", or from an approved request) can both see an empty queue and **both grab**. Two downloads for one film; the second import is blocked as "not an upgrade". The unique index only stops the same torrent twice. | High | One lock per item (kind + id) around evaluate-and-grab, so the second caller sees the first one's download in `InQueue`. Manual grabs take the lock as well, but are never refused: grabbing a second release on purpose stays the person's choice. Test: two concurrent `decide` calls against a fake client that holds `Add`. |

### Job queue (`internal/jobs/jobs.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| J0 | `Enqueue` (duplicate guard), `ClaimJob`, `CancelQueuedJob`, `UpdateJobProgress` | Checked, no problem: the guard's read and insert share one `BEGIN IMMEDIATE` transaction, and the others are single statements with their own `WHERE status = …`. | none | |
| J1 | `Cancel` (jobs.go:303–319) | A job is claimed (status `running`) a moment before the worker lists it as running. Cancel in that gap finds it in neither place and answers "job already finished", and the job runs to the end. | Low | When the conditional cancel changes no row, look at the job again: if it is `running`, wait for the worker to register it and cancel it. |
| J2 | `execute` → `FinishJob` / `RetryJob` (jobs.go:425–439) | Unconditional, but only the worker that claimed the job writes them, and `RequeueRunningJobs` runs before any worker starts. Safe today; one `AND status = 'running'` would keep it safe. | Low | Add the condition; log when no row changed. |

### Scheduler (`internal/scheduler/scheduler.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| S1 | `RunNow` (scheduler.go:308–330) | Reads the schedule, queues the job, then writes `next_run` back from the read. If the scheduler advanced the schedule in between (it was due), the old, already-passed `next_run` is restored and the schedule fires again at once. The queue's duplicate guard usually absorbs it; when the first job has finished, it runs twice. | Medium | A query that sets only `last_run` and `last_job_id` for Run now. |
| S2 | `RunDue` and `Update` (scheduler.go:154–183, 285–303) | `RunDue` computes `next_run` from the interval it read; an interval saved by the owner in between is ignored for one cycle. `Update` computes `next_run` from a `last_run` that may have just changed. | Low | Compute and write inside one transaction that re-reads the row. |

### Requests (`internal/requests/requests.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| R1 | `reconcile` → `MarkRequestAvailable` (requests.go:724–737) | Runs from the bus subscriber (after each import) and from the scheduled request sync, each on its own stale list. Both can mark the same request available, and each publishes `request.available`: the requester and the watchers are **told twice**. | High | `UPDATE … WHERE id = ? AND status IN ('approved', 'searching')`; publish only when a row changed. |
| R2 | `reconcile` → `SetRequestStatus(Searching)` (requests.go:738–746) | Written unconditionally from a stale `approved`. It can turn a request that just became `available` back to `searching` (then R1 announces it again), or turn a request the owner just undid or declined back to `searching`. | High | `… WHERE status = 'approved'`. |
| R3 | `decide` → `DecideRequest` (requests.go:378–413) | Approve and Decline are checked against a read, then written unconditionally. Two admins (or a double click) can approve and decline the same request: the title is added to the library and the request says declined, or the reverse. | Medium | `… WHERE id = ? AND status = 'pending'`; 409 "already decided" when no row changed, before adding to the library where possible. |
| R4 | `Undo` → `ResetRequest` (requests.go:499–545) | The checks (not available, nothing downloading) and the reset are separate. A grab or import landing between them leaves a `pending` request for a title that is downloading or on disk. | Medium | Reset with `WHERE status = <read>`, and do the check and the reset in one transaction. |
| R5 | `itemRemoved` → `SetRequestStatus(Failed)` (requests.go:684–694) | Unconditional from a stale list; narrow. | Low | `… WHERE status IN ('approved', 'searching')`. |
| R6 | `Create`: quota and duplicate checks, then insert (requests.go:181–270) | Two requests sent at the same moment by one member can both pass the quota check, or both pass the "already requested" check. | Low | Check and insert in one transaction. |

### Indexers (`internal/indexers/health.go`, `search.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| I0 | `record` and the RSS position (health.go:85–145, search.go:471–482) | Checked, no problem: both read and rewrite the whole status row, but both hold the service's mutex while they do. | none | |
| I1 | `ClearBackoff` (health.go:250–258) | The owner's "clear back-off" is a single statement, but it doesn't take that mutex. Pressed while a failed call to the same indexer is being recorded, the record writes the old failure count and back-off time straight back. | Low | Take the mutex in `ClearBackoff`. |

### Notifications (`internal/notify/dispatch.go`)

| # | Where | What can be lost | Severity | Proposed fix |
|---|---|---|---|---|
| N1 | `Deliver` (dispatch.go:361–398) | Lists the due messages, sends each (HTTP), then marks it sent. It is called from the delivery loop and from `SendDigest` (the "send now" button runs on a web request). Two calls at once send the same messages **twice**. | Medium | Claim before sending: `UPDATE notify_outbox SET status = 'sending' WHERE id = ? AND status IN ('queued', 'held')`, or one mutex around `Deliver`. Put `sending` rows back to `queued` at start-up. |
| N2 | `SendDigest` saves the whole notification settings to record `LastSent` (dispatch.go:609–611); `subtitles/health.go:475` does the same for subtitle settings | Settings are JSON blobs: load, change one field, save all. A background save can write over a change the owner saved a moment earlier. | Low | Keep run-time facts (`LastSent`, health results) under their own settings key, away from what the owner edits. |

### Looked at, no change proposed

- **Films, episodes, tracks, albums:** no status column; "on disk" is `file_id`, set inside the import's transaction. Their safety follows from D3 (one import per download at a time).
- **Storm warnings:** `ClearStormWarning` already has `AND status = 'open'`. Fix, dismiss and reopen are owner actions on one row; to be re-checked in stage 2 against the evaluator's upsert.
- **Migration runs:** queueing a run is already compare-and-set (`QueueMigrateRun` reports rows changed) and only one runs at a time (pool of 1).
- **Media servers, subtitle providers:** "last checked" facts, where the last writer winning is right.

## 4. The event bus and live updates (`internal/events`, `internal/api/sse.go`)

`Bus.Publish` never blocks: when a subscriber's buffer is full, the event is dropped and a counter goes up. That is right for a browser tab, and wrong for the parts of the product that act on events.

| # | Subscriber | Buffer | What a dropped event costs | Severity | Proposed fix |
|---|---|---|---|---|---|
| E1 | Notifications (`notify.Run`) | 256 | The loop sends the due messages over HTTP (up to 20 s each when a service is slow) before it reads the next event. Events that arrive meanwhile wait in the buffer; past 256 they are dropped, and those notifications are **never sent**. It takes a flood: item 25's disk scan (one `health.changed` per missing file, before v0.2.2) would have done it. | Medium | A subscription that doesn't drop: an unbounded queue between `Publish` and the reader (events are small and bursts end). Used by every in-process subscriber that acts on events. |
| E2 | Requests (`requests.Run`) | 128 | A dropped `import.done` leaves a request at "searching" until the next scheduled request sync notices. | Medium | Same. |
| E3 | Media servers (`mediaserver.Run`) | 64 | One Plex or Jellyfin call per import, in the loop (8 s timeout when the server doesn't answer). There is one event per download, so it takes more than 64 imports queued behind slow calls: a large batch of albums landing together, say. A dropped event means that folder is **not refreshed**, and nothing retries it. | Medium | Same. |
| E4 | Subtitles (`subtitles.Run`) | 64 | A dropped `import.done` means no subtitle search for that file until the scheduled search. | Medium | Same. |
| E5 | Storm warnings (`app/films.go:86`) | 64 | None: it counts changes inside the filter, and any one event queues the evaluation. | none | |
| E6 | Browser streams (`sse.go`) | 256 | A slow tab misses events and shows old state until something else refetches. The browser isn't told. (After a disconnect the web app already refetches everything.) | Low | When a stream's subscription has dropped events, send one `resync` event; the web app refetches as it does after a reconnect. |

Also: `Dropped()` is only read by a test. Stage 2 adds it to System's status or the log, so drops are visible on the owner's install.

## 5. Tests that sleep instead of waiting on a condition

There are 22 `time.Sleep` calls in tests. Most are inside polling helpers (`waitFor`), which is fine. These are not:

| Test | Sleep | Risk | Proposed fix |
|---|---|---|---|
| `mediaserver/service_test.go` `waitSubscribed` | Gives up after 1 s **without failing**, then the test publishes to a bus nobody is listening to yet. | Can fail under load with a confusing message. | Fail when the subscriber never appears; better, have `Run` signal that it is subscribed. |
| `app/system_test.go:371` (restart test) | 300 ms for `Serve` to start before asking for a restart. | A restart requested before the server is up. | Wait for the listener (the health endpoint answers). |
| `requests/seerr_test.go:94` | 50 ms for another goroutine to commit and release the write lock. | The next call can meet the lock still held; it then waits on the busy timeout, so slow rather than wrong. | Wait on a channel closed after the commit. |
| `metadata/images/images_test.go:23` | A 50 ms handler, "long enough" for 19 other goroutines to queue behind the first fetch. | If a goroutine starts after the first fetch is done, it reads the cache: still one hit. Safe as written. | None. |
| `app/cleanup_test.go:48`, `app/app_test.go:332` | Sleep, then check that something did **not** happen. | Can't fail falsely, but can pass when the product is wrong (the thing happens later). | Wait for a positive signal (a poll completed) before the negative check. |
| `app/offsite_test.go:102` | 1.1 s between backups for a new file name. | Slow, not flaky. The product names backups by the second; two in one second collide. | Leave; note for a later change to the fake clock. |
| `app/p95_test.go:108` | 500 ms "let the start-up jobs settle" before timing. | The timings are only asserted outside the race step. | Wait for the job queue to be empty. |

The polling helpers themselves use fixed deadlines of 5 to 30 s. Under the race detector on a starved machine, the 5 s and 10 s ones are the likeliest to expire; the stress results in section 2 say which did.

## 6. Plan for stage 2 (as written in stage 1)

1. Rebase on `main` once v0.2.2 is tagged; keep its item 28 fix and build on it.
2. Fix D1–D7, G1, J1–J2, S1–S2, R1–R6, I1, N1–N2 and E1–E6, each with a test that fails on the old code. Where the race needs an interleaving, the test holds the fake client (or a hook) between the read and the write, so it is deterministic.
3. Fix every flaky test from section 2 at its cause.
4. CI: `-shuffle=on` on the race step; measure a second `-count=2` pass and report its cost.
5. Run the harness clean for a stated number of iterations before asking to tag.

## 7. Stage 2: what was done

v0.2.2 (a7c3795) was merged into the branch, not rebased under it: the branch was already pushed, and a rebase would have needed a force-push.

### 7.1 Each finding

"Red first" means the test was run against the code before the fix and failed there. A test listed without it covers a new entry point, where there was no old function to run it against.

| # | Outcome | Test |
|---|---|---|
| D1, D1a, D6 | **Fixed by v0.2.2** (item 28): the poll's writes and the put-back are compare-and-set. Nothing added. | v0.2.2's `TestPollDoesNotOverwriteANewerStatus` |
| D1b | Fixed with D3: a job that starts while the download is back at `downloading` no longer claims it. | `TestOneImportAtATime` (red first) |
| D2 | Fixed: `Remove` marks the row before it asks the client. (v0.2.2 had made the poll's "failed" write conditional, which wasn't enough: between the two steps the status was still `downloading`.) | `TestRemoveMarksTheDownloadBeforeTheClientForgetsIt` (red first) |
| D3 | Fixed. v0.2.2's `ClaimImport` compared against whatever status the job read, so a second job that read `importing` won (importing to importing), and so did one that read `removed`. Now only `completed` or `blocked` can be claimed; downloads left `importing` by a shutdown are put back at start (`ResumeImports`). | `TestOneImportAtATime` (red first), `TestInterruptedImportsResume` |
| D4 | Fixed: the import's outcome is written only from `importing`, with a context that survives a cancelled job; a crash in the importer becomes an error instead of a download stuck at `importing`. | `TestRemoveDuringImportStaysRemoved` (red first, app level), `TestImportOutcomeKeepsARemove` |
| D5 | Fixed: `RetryImport` is compare-and-set; the handler answers 422 "Already being imported". | `TestRetryImportOnlyWhenWaiting` |
| D7 | Fixed: clean-up takes turns and re-reads the row. | `TestRemoveAfterImportRunsOnce` (red first) |
| G1 | Fixed: a lock per item around evaluate-and-grab. | `TestTwoSearchesGrabOnce` (red first: two downloads), `TestItemLocksTakeTurnsPerItem` |
| J1 | Fixed: a cancel that finds a job running but not yet listed leaves word for its worker. | `TestCancelAJobThatJustStarted` (red first) |
| J2 | Fixed: `FinishJob` and `RetryJob` apply only to a running job. | `TestFinishOnlyARunningJob` (not run red) |
| S1 | Fixed: Run now writes only the last run and its job. | `TestRunNowKeepsANewerNextRun` (red first) |
| S2 | Fixed: one transaction for read and write. | `TestRunDueUsesTheIntervalAsSaved` (red first) |
| R1 | Fixed. | `TestRequestAvailableIsAnnouncedOnce` (red first) |
| R2 | Fixed. | `TestStaleReconcileDoesNotUndo` (red first) |
| R3 | Fixed: Approve claims the request first, and puts it back if the title can't be added. | `TestDeclineDoesNotOverwriteAnApproval` (red first) |
| R4 | Fixed: the reset is compare-and-set and comes before removing what the request added. | No test of its own: the household tests cover Undo's ordinary path. |
| R5 | Fixed. | `TestItemRemovedLeavesADecidedRequest` (passes on old code too: it guards the ordinary path) |
| R6 | Fixed. **Worse than rated in stage 1** (Low): 12 identical requests sent at once saved 10 to 12 rows, past the quota. | `TestSameRequestSentAtOnce` (red first, 3 runs of 3) |
| I1 | Fixed: `ClearBackoff` takes the lock. | None: the gap can't be reached from a test without a hook in the product. |
| N1 | Fixed: one delivery at a time. | `TestTwoDeliveriesSendOnce` (red first) |
| N2 | Fixed for notifications. The subtitles case in stage 1 was wrong: it loads and saves back to back, once, after an import of Bazarr settings. No change there. | `TestDigestKeepsSettingsSavedMeanwhile` (red first) |
| E1–E4 | Fixed: `events.SubscribeQueued`, capped at 50,000 waiting events. | `TestEveryImportRefreshesItsFolder` (red first: 65 of 200), `TestQueuedSubscriberLosesNothing`, `TestQueuedSubscriberCloseWhileFull` |
| E5 | No change needed, as found. | |
| E6 | Fixed: a `resync` event, at most one every 5 s per stream; the web app refetches. Housekeeping logs dropped events. | `TestSlowBrowserIsToldToResync` (red first) |
| F1 | Fixed in the product: spacing counts from the previous answer. | `TestSpacingCountsFromTheAnswer` (red first, every time, no load needed) |

### 7.2 Tests that slept

| Test | Outcome |
|---|---|
| `waitSubscribed` (mediaserver) | Fixed: fails if `Run` never subscribes, instead of going on in silence. |
| Restart test's 300 ms | **Not a bug.** A restart asked for before the server is listening is kept (the channel holds one), so the sleep can't lose it. Left. |
| `TestSeerrRequestsSurviveABusyDatabase` | Fixed: waits for the lock's release on a channel. |
| `TestRemoveAfterImportWhenSeedingStops` | Fixed: waits for the download to be marked, then for the poller to have looked three more times (`QBit.InfoCalls`). |
| `TestTenThousandItemsP95` | Left, after a wrong turn. Waiting for the start-up jobs to finish failed under the race detector, where a 10,000-item library's start-up searches run for minutes (see 7.3). The short settle is right: the APIs are meant to be timed while those jobs run, and the budgets are only asserted without the race detector. |
| Secrets-in-logs check (`app_test.go`) | Left. It can't fail falsely, and there is no signal to wait on for "nothing more will be logged". |
| Image-cache and off-site tests | Left, as found: safe, or slow rather than flaky. |

Found on the way: `series_test.go` wrote the fake indexer's `Hidden` map while the indexer could be serving. It now goes through `Indexer.Hide`, under the fake's lock.

### 7.3 CI

- **The race step is shuffled:** `go test -race -count=1 -shuffle=on -timeout 30m ./...`. A test that depends on another one having run first now fails in CI, with the seed printed, instead of at a release.
- **Its time limit is 30 minutes, up from 20.** It takes 8 on an idle PC, and ran out of its 20 once while the stress runs were using half the machine. Two CI runs at once would be close to that too.
- **A second pass** runs ten packages twice over, shuffled again: `go test -race -count=2 -shuffle=on` on acquire, downloads, events, importer, jobs, mediaserver, metadata, notify, requests and scheduler. These are where things run at the same time, and they are the cheap part of the suite.
- **A green CI image records its commit** in `/ci-green`, which `tools/release.ps1` reads.
- **CI can't be built from a linked git worktree** (it reads git inside the build, and a worktree's `.git` is a pointer to a Windows path). The release command builds it from a clean clone of the commit.
- **The stress harness stays on demand** (`make stress`).

**Cost, measured** in the stress image on the build PC (32 CPUs, no limit, build cache warm):

| Step | Time |
|---|---|
| Race step, shuffled, whole suite | 8 min 10 s (490 s), of which `internal/app` is 488 s |
| Second pass, `-count=2` on the ten packages | 49 s |
| A second pass over the **whole** suite instead (not adopted) | about 8 min more, by the first row |

So CI grows by under a minute on a run of 15 to 25 minutes. Running everything twice would add about 8 minutes to every CI run to repeat `internal/app`, which the stress harness does better (many orders, a starved CPU) when asked. Shuffling only changes the order; I didn't time the same step unshuffled, so there is no measured difference to give for it.

**The timing run earned its keep.** Its first attempt failed, on a change of mine: I had made `TestTenThousandItemsP95` wait for "no job running", which never happens within a minute on a 10,000-item library under the race detector. That is reverted. Its log also showed job results being lost while the test's seeding held the database for more than 5 seconds, which is J3 below: a real bug.

| # | Finding | Outcome | Test |
|---|---|---|---|
| J3 | `execute` → `FinishJob` when the database is busy (jobs.go): the write waits 5 s (the busy timeout), fails, and the worker logged it and moved on. The job stayed `running` for good, and the duplicate guard (`FindActiveJob`) then refused to queue that kind and arguments again until a restart. A stuck `rss_sync` means no more RSS syncs. Same family as item 26. **High.** | Fixed: the worker keeps trying to record the result (250 ms, doubling to 5 s) until it is saved or the app shuts down. A busy database while claiming a job is logged at debug, not as an error. Two other writes that record something already done wait out a busy database the same way (`db.RetryBusy`): an import's outcome, which would otherwise leave a download `importing` now that only `completed` or `blocked` can be claimed, and a notification's "sent", which would otherwise be sent again. | `TestJobResultSurvivesABusyDatabase` (red first: still `running`), `TestImportOutcomeWaitsOutABusyDatabase`, `TestRetryBusy` |

### 7.4 Stress proof

Every run: the stress image, `-race`, a new shuffle seed each iteration, 4 busy loops, in a CPU-limited container. One iteration is one full `go test` run of the packages named.

**Round 1**, on d964da4 (every product fix in 7.1 in place):

| Packages | CPUs | Iterations | Failures |
|---|---|---|---|
| Whole suite | 8 | 1 (25 min), then stopped | 1: `TestCrossDeviceImportAndRecycle`, seed 87705995050 |
| The concurrency packages, plus indexers, subtitles, library, musicscan | 2 | 8 (28 min) | 0 |
| The three MusicBrainz tests of F1, plus the new one | 1 | 38 (28 min) | 0. Before the fix: 7 of 30. |

The failure was field notes item 36: test apps ran their schedules a minute after starting, so an automatic upgrade search could grab in the middle of a test. Fixed in the test harness, and the product's misleading answer with it.

**Round 2**, on 2e5aa11:

| Packages | CPUs | Iterations | Failures |
|---|---|---|---|
| Whole suite | 10 | 3 (53 min) | 1: `TestImportLinksFilesInPlace`, iteration 3, seed 765498466188 |
| `internal/app` | 12 | 4 (64 min) | 0 |
| The concurrency packages, as above, plus db | 2 | 15 (45 min) | 0 |

The failure was "timed out waiting for the carried series to come in": a flat 30 seconds for a job that links thousands of episode files, in a test whose other waits are multiplied by ten under the race detector.

- **Cause: not proven.** The same seed passed when run again with the machine otherwise idle (14 min for the iteration, against 17), and the test alone passed 8 of 8 on 2 CPUs with 8 busy loops. So it depends on load, not on test order. The job was either slow or waiting to retry after a busy database (item 26's pattern); the failure's own log would have said which, but the test helper printed another test's log.
- **Fixed, both:** the test now waits for the `migrate_series` job itself to finish and fails at once, with the job's message, if the job fails. And a failed wait prints the log of the test's own app (`logsOf`), not of whichever app started last.

**Round 3** runs on the release commit itself, so its numbers can't be in this file. They are in the release report.

**What this shows, and what it doesn't:**

- The race detector reported **no data race** in any run, in stage 1 or stage 2.
- Each round found one more timing-sensitive test, and none of those two was a race in the product: one was the test harness letting schedules fire, one a deadline too short for a starved machine.
- About 75 waits in the `internal/app` tests still have flat deadlines of 5 to 30 seconds. Two rounds at these loads tripped one of them. A machine starved harder than this could trip another; when one does, the fix is the one used here: wait for the thing that finishes, not for a time.

### 7.5 Not done, and unverified

- **Nothing here was seen on the owner's install.** Every finding came from reading the code or from the stress run, and each fix is proved by a test, not by the real stack.
- **I1 has no test**, and J2 and R5's tests were not run against the old code.
- **R4 (Undo)** has no race test of its own.
- **Severities** in section 3 are judgements from reading the code. R6 shows they can be wrong in either direction.
- **Not audited:** the *arr importer's own writes beyond what section 3 lists (one run at a time), the subtitle and music-scan pipelines' internal state, and the web app's optimistic updates.
- **The real MusicBrainz** was not contacted: the new spacing is proved against the fake.
