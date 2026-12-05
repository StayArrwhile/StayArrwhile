# StayArrwhile v0.4.0 (pre-release)

v0.4.0 is **the autopilot**. StayArrwhile now keeps downloads moving and safe by itself, and tells you what it did. Three new parts share one engine. Each has **Off**, **Ask me** (or **Warn only**) and **Automatic**, the manual way stays, and every step it takes is written to Activity with its reason:

- **Stuck-download rescue (F8):** a torrent with no seeders, one stuck fetching its metadata, or one crawling below a speed floor for too long is removed with its data, blocklisted and searched for again. Never on a private tracker, unless you say so.
- **A self-healing Needs you (F13):** a held-up import whose cause can go away (files not there yet, a copy that failed, a busy share, a recycle bin that can't be made) is tried again by itself. Only what it can't fix reaches Needs you, with what it tried.
- **The VPN guard (F15):** if the VPN drops, every torrent is paused until it's back, and "▲ VPN down: torrents paused" says so in System and on Home. It asks nothing outside your box.

It also fixes **items 64, 67, 68, 69, 70, 71, 73, 74 and 75** (below). And every release from this one on is made faster and goes through the new security checks: see "Faster, checked releases".

It is still a pre-release for testing on your own setup, not 1.0. The [v0.3.3](release-notes-0.3.3.md) and earlier notes still apply in full.

## Read this first: what changes on its own

The settings are on a new page, **The bridge · Autopilot**, in three groups: **Stuck downloads**, **Held-up imports** and **VPN guard**.

| What | Before | Now (and how to keep the old way) |
|---|---|---|
| A torrent nobody is seeding | Sat in the queue until you removed it | **Automatic:** after 15 minutes of grace and 1 hour with no seeders, it is removed with its data, blocklisted and searched for again, at most 3 times for one title in 30 days. Under Stuck downloads, **Ask me** puts each one in Needs you first, and **Off** leaves them. |
| An import held up because the folder wasn't there yet, or a copy failed | A card in Needs you with Try again | **Automatic:** tried again after 2, 10 and 30 minutes. Meanwhile it is in Activity's Waiting ("◐ Fixing itself"), and it reaches Needs you only after the last try. Under Held-up imports, **Ask me** or **Off** keeps the old way. |
| A recycle bin that can't be created (a NAS share refusing a folder name) | The upgrade stopped in Needs you | **Automatic:** the old file goes to a `_recycle` folder beside the library folder instead, and a card tells you. It is emptied after the same number of days as your bin. |
| OpenSubtitles refusing the same search over and over | Tried again every 6 hours, with a warning each time | After the same refusal twice in a row, that search leaves the schedule. One card says why, with **Try again**. A search by hand still works. |
| The VPN dropping | Torrents carried on over your own connection | **Off until you choose.** Under VPN guard: **Pause automatically** or **Warn only**. |

![The bridge · Autopilot, on a computer and on a phone](brand/release/0.4.0/autopilot.webp)

## New: stuck-download rescue (F8)

- **The rules:** no seeders for 60 minutes, still fetching its metadata after 30 minutes, or below 20 KB/s for 2 hours. Each has its own time, and 0 turns a rule off. A new download gets 15 minutes of grace before any clock starts.
- **Never on a private tracker** (on by default). That means a torrent marked private, by itself or by qBittorrent, or one from a private Cardigann site. Those torrents count towards your ratio, and a removed one can't always be got back.
- **Every rescue says why:** in History ("▲ Rescued"), in Activity's new **Autopilot** list, and under the download while the rules watch it, for example "Autopilot · No seeders for 40 min: rescued (removed, blocklisted, searched again) at 1 h if it doesn't pick up."
- **After 3 rescues of one title in 30 days, it stops and asks.** The card ("Northlight keeps getting stuck") lists every release it tried and offers **Search by hand**, **Rescue once more** and **Keep waiting**.
- **Ask me:** a card ("Northlight is stuck · No seeders for 1 h 5 min") with **Rescue now** and **Keep waiting**. Keep waiting means the rules leave that download alone.

![Activity before and after: the Autopilot list says what it did by itself, and why](brand/release/0.4.0/activity-1440.webp)

## New: a self-healing Needs you (F13)

- **What it fixes by itself:**
  - a download folder that isn't there yet (it asks the client where the files are each time);
  - a copy that failed;
  - an old file that couldn't be moved aside;
  - an album whose track list hadn't arrived;
  - a disk that was nearly full.

  A sample, the wrong film or "not an upgrade" needs your decision, so those go straight to Needs you, as before.
- **Every try is shown,** in Activity's Autopilot list, and on the card if it gives up: "Tried 3 times by itself", one line for each try.
- **A recycle bin that can't be created** gets a stand-in, so the upgrade goes ahead, and a card asks you to fix the setting or keep the stand-in.
- **Subtitle refusals (item 68)** are this kind of problem too (below).

## New: the VPN guard (F15)

- **How it tells, without asking anything outside your box:**
  - the network interface qBittorrent is bound to (its Advanced · Network interface setting) is gone or has no address;
  - or an interface StayArrwhile itself sees (such as `wg0` or `tun0`) is down, when it runs on the VPN's network.
- **An address check, only if you want one.** It calls an address *you* type in, which answers with your public IP, and compares that with your home address. It is off and empty on a new install, and the [privacy page](privacy.md) lists it.
- **Pause automatically** pauses every running torrent in the client, other apps' too but not the ones you paused yourself, and any grab while the VPN is down. Once the VPN is back, it resumes exactly those. **Warn only** says so and leaves them running.
- **"▲ VPN down: torrents paused"** shows in System's health checks and in Home's Needs you. The rescue waits while the VPN is down, so a dropped VPN never counts as "no seeders".

![Home before and after: Needs you says the VPN is down, with Open System](brand/release/0.4.0/home-1440.webp)

## Fixes

- **Item 64: a subtitle no longer writes its work files beside the video.** The download and the sync's output stay in a local work folder, and only the finished subtitle file is written to the library. On a NAS share, every clean-up of those files used to land in its recycle bin.
- **Item 67: indexers behind FlareSolverr no longer time out together.**
  - StayArrwhile queues its FlareSolverr challenges itself, one at a time by default (**Challenges at once**, under Indexers · Search and FlareSolverr).
  - An indexer behind FlareSolverr gets FlareSolverr's own timeout plus a margin, and the time it waits for its turn doesn't count against it.
  - Each indexer has its own **Search timeout (s)** in its settings (0 keeps the default), and FlareSolverr's health line says how many challenges are waiting.
- **Item 68: OpenSubtitles' "Invalid domain".**
  - A refusal now says which call it was (sign-in, search or download) and which host answered, never the key.
  - The address that sign-in hands back is used for every call after it, however it is written.
  - The same refusal twice in a row takes that search off the schedule, with one card and the next step.
- **Item 69: a removed release can be grabbed again.** After "Block and search again", grabbing the same release by hand said "already in the queue". Now it is grabbed, and History says "Grabbed again".
- **Item 70: on an iPhone home-screen app, the top bar sits below the status bar,** and clear of the notch when the phone is held sideways.
- **Item 71: a phone has a search field you can see.** Discover, Home and the library open with "Search films, series and people", which opens the same search.
- **Item 73: the top bar's links never run under Search.** Between about 860 and 1300 px wide, the last links go into a **More** menu instead.
- **Item 74: a held-up import's card keeps its poster** while other downloads update.
- **Item 75: a film with no poster keeps its words readable.** The shapes drawn in place of a poster now stay inside the picture's box. One reached below it, under the card's words, where accessibility checkers read it as their background.

![Home and Discover on a phone, before and after: a search field you can see](brand/release/0.4.0/phone-390.webp)

## Faster, checked releases

Nothing here changes how StayArrwhile runs on your server. It changes how each release is made and checked before it reaches you.

### Faster (field notes item 66)

A release of a few small fixes used to take hours. The full checks ran one after the other (about 46 minutes), and any failure meant another full round. Now:

- **A pre-flight first.** `make preflight` (or `node tools/preflight.mjs`, or `tools\release.ps1 -Preflight`) checks the generated code, then runs the linters, the unit tests and the web build side by side. Then it runs the browser tests for the screens that changed since the last release. It reports every failing check at once, not one per round. For a small fix it takes about 4 minutes. The release command runs it before it runs CI itself.
- **Browser tests in parallel lanes.** Each lane is a server of its own, with its own fake services and its own data, so six run side by side.
- **CI's checks side by side.** Lint, the race-detector suite, the long runs, the web tests and the security scans now run at the same time, and the browser lanes follow. Builds, dependencies and scanner databases are cached between runs. The slowest package's race tests (about 22 minutes on their own) are split into eight shards. The timed performance budgets still run last, on their own. **No check was dropped.**
- **A green CI result is kept for each commit**, so a release of a commit CI already passed reuses that result. When it can't, it says why: CI is still running, CI failed, or the commit was never pushed.

Measured on the build PC:

| | Before (v0.3.3) | Now |
|---|---|---|
| Full CI | 45.8 min | about 16 min with the security checks (15.8 and 16.8 measured warm; 22.1 on their first run) |
| Browser suite | 11.1 min (one at a time) | 4.5 min (6 lanes) |
| Race-detector suite | 22.5 min | 3.3 min, plus the two 10k-library tests (9.6 min) beside it |
| Pre-flight | none | about 4 min for a small fix (103 s before the browser tests) |
| A small fix release, CI included | about 50 min when nothing fails, hours with a failing round | about 26 min when nothing fails (4 for the pre-flight, 16 for CI, about 6 for the release command with its image checks), and a failure usually shows in the 4-minute pre-flight |

### Checked (field notes F27)

From this release on, every release passes a set of security checks, and a report of them comes with the release: `stayarrwhile-<version>-security.md`, beside the Windows bundle and inside it. A finding fails the release unless `deploy/security/allowlist.yaml` lists it with a reason, a review date and an expiry date of at most six months.

- **The code:**
  - govulncheck on the Go dependencies (only code StayArrwhile actually calls fails);
  - OSV-Scanner on `go.mod` and the web app's `package-lock.json`;
  - `npm audit` (any level for what the web app ships, high and critical for build tools);
  - Trivy on the source tree (dependencies, Dockerfiles, secrets);
  - hadolint on the Dockerfiles;
  - staticcheck, inside the linter.
- **Secrets:** gitleaks over every commit since the last release, on top of the existing scan for the owner's own keys.
- **The image:** Trivy on the image (Alpine, ffmpeg, alass and the binary), and a check that it runs as a non-root user, on a read-only root filesystem, with every Linux capability dropped.
- **The running app:** an OWASP ZAP baseline scan (headers, cookies, redirects).
- **Privacy, proven by a test.** The image runs on a Docker network with no way out, and every packet it sends is captured. Run as a new install with nothing set up, it must send **nothing at all**, not even a DNS lookup. With every service pointed at fake ones, it may reach **only those**. The web app is also checked to load nothing from outside your server: no fonts, CDNs or analytics.
- **Supply chain:** a CycloneDX SBOM (software bill of materials) for the image and one for the binary, both with the release.

- **Signed checksums:** a `SHA256SUMS` file covers the bundle, the report, the SBOMs and the image's digest. It is signed with the project's own key (cosign, offline: nothing goes to a public log). Check a download with the public key `deploy/cosign.pub`:
  ```
  cosign verify-blob --key cosign.pub --bundle <SHA256SUMS>.sigstore.json --insecure-ignore-tlog=true <SHA256SUMS>
  tr -d '\r' < <SHA256SUMS> | sha256sum -c -
  ```
  (`--insecure-ignore-tlog` only says there is no public log to check against, by choice. v0.4.0's `SHA256SUMS` ends in a Windows line ending, so `tr -d '\r'` strips it before `sha256sum` reads it; the signature covers the file as it is. Field notes item 77.)

What the first runs found, and what was done:

- **Fixed:**
  - two moderate advisories in build tools that only Storybook uses (glob and minimatch);
  - an OpenSSL fix (CVE-2026-124709) the image's base didn't have yet: the image now takes the latest security fixes of its Alpine branch every time it's built;
  - three style warnings in the CI Dockerfile.
- **Reviewed and listed, with a reason and an expiry date:**
  - unpinned Alpine and apt packages: the base image pins the branch, and Trivy checks the result on every release;
  - the build-only CI images running as root;
  - the web app's style policy allowing inline styles: scripts are still only the app's own;
  - an example address in a form's placeholder.
- **Nothing found by:** govulncheck, `npm audit`, gitleaks, the web-bundle check and the egress test.

## Upgrading

- **Two database migrations** (00018 for the autopilot, 00019 for indexer timeouts) run by themselves at start. A backup is taken first, as for every version change.
- **New defaults to look at:** The bridge · Autopilot. The rescue and the self-healing start on **Automatic**, and the VPN guard starts **Off**.
- Install as usual (Docker: pull and restart; Windows: unzip the bundle over the old one).
