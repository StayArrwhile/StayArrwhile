# Making a release

A release is one pull request, one command, and the owner's check of the draft. Everything a release builds and tests runs on GitHub's runners: the images, the Windows zips, the test installs, the security checks and "By the numbers". The release PC builds and runs nothing: it starts and waits for the runs, downloads what they made, checks it, signs the checksums offline and makes the draft.

| | Who | What |
|---|---|---|
| 1 | a maintainer | The release's pull request: the notes, then `tools\release.ps1 -Version vX.Y.Z -Prepare` writes the version and opens it. It merges like any pull request. |
| 2 | the release PC | `tools\release.ps1 -Version vX.Y.Z`: CI's verdicts, the candidate tested on GitHub's runners before anything is public, the tag, the published image, the zips built and tested from that exact image on GitHub's runners, the files checked and the checksums signed here, a draft release. |
| 3 | the owner | Checks the draft on GitHub and publishes it. Then the after-release pull request. |

## Where each part runs

| Where | What |
|---|---|
| GitHub's runners: [`release.yml`](../.github/workflows/release.yml) (the work is [`tools/release/build.ps1`](../tools/release/build.ps1)) | The **candidate**, on main at the release commit, before the tag: an amd64 image built from the commit, its smoke test, a Windows bundle, a fresh install and an upgrade from the previous release (the bundle's own `install.ps1`, under PowerShell, with the runner's Docker), and the security checks (gitleaks, Trivy, Syft, ZAP, the egress test, judged by `tools/secreport` with the Nightly's code scans). The **assets**, on the tag, after Images published it: the image read from both registries as anyone would read it, its revision and keyless signature checked, both zips built from its exact digest and each installed fresh and as an upgrade, the security checks again, and "By the numbers". It reads no secret and its token only reads: nothing it does can publish. |
| GitHub's runners: [`images.yml`](../.github/workflows/images.yml) | The image, published when the tag is pushed (Docker Hub and ghcr.io, amd64 and arm64, signed keyless) as `vX.Y.Z` and `X.Y.Z`; `X.Y` and `latest` when the owner publishes the release. |
| The release PC: [`tools/release.ps1`](../tools/release.ps1) | Light git (the checks, the secret scan, the tag), `gh` (CI's verdicts, starting and waiting for the runs, downloading their files, the draft), reading the registries over HTTPS, the privacy check (the owner's details are known only here) and the signing step: `cosign` with the project's key, offline, in a container with no network. |

## What the release PC needs

- **A checkout of this repo.** The release's files go to its `dist\` folder (git-ignored).
- **git signed in as an admin of the StayArrwhile organisation.** Only an org admin may push a `v*` tag (the repo's rules), and the command pushes the release's tag with this checkout's git credentials.
- **`gh` signed in** (`gh auth login`) as a maintainer who can start workflows and read the repo's variables. Reading GitHub's packages needs the `read:packages` scope (`gh auth refresh -h github.com -s read:packages`): the check before the tag asks for it when ghcr.io refuses a read.
- **Docker Desktop, running, for the signing step only.** `cosign` signs the checksums in a container with no network (`tools\security\signing.ps1`). Nothing is built or run in it.
- **Node**, only when main's newest commit is documentation only: the release then runs CI's own classifier (`tools/ci/changes.mjs`) over what changed since the last Full (step 3).
- **The private folder**: a folder outside any repo that holds what no repo may:

  | File | What it's for |
  |---|---|
  | `.dev\cosign.key`, `.dev\cosign.password.dpapi` | The key that signs every release's `SHA256SUMS`, and its password, made once with `tools\signing-setup.ps1`. The password is protected with Windows DPAPI, so only that Windows account on that PC can use it: the signing happens there. The public half is `deploy\cosign.pub`. |
  | `secrets.txt`, `.dev\tmdb.key` | Optional: keys the secret scan looks for in the commits since the last release. With neither, create an empty `secrets.txt` to say there are none. |

  Tell the command where it is in one of three ways: `-PrivateDir <folder>`, the environment variable `STAYARR_PRIVATE_DIR`, or the folder on the first line of `.dev\private-dir.txt` in the checkout. Without one, it stops and says so.
- **`.dev\owner-details.txt`** in the checkout: the privacy check's list, one per line, of the details this PC can't learn by itself (a NAS share's name, a server's address). The check adds the Windows user name, the e-mails in the history and this PC's home-network addresses itself. The release stops if the file is missing.
- **Docker Hub and GitHub's registry**: the repo variable `PUBLISH_IMAGES` set to `true` (without it Images publishes nothing, and the release stops before its tag, saying so), and the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (a Docker Hub access token with Read & Write) in the `registries` Environment, below. Without those two, a release's Images run fails and publishes nothing; only the Nightly then goes to ghcr.io alone.

### The first publish

No image has been published yet, so neither registry has the repository the first release goes to. Docker Hub answers a read of a repository that isn't there with a refusal (401), not "not found", and ghcr.io answers an anonymous read the same way (403). So before the tag, the release asks each registry's own API whether the repository is there (Docker Hub's repositories API, GitHub's packages API through `gh`): "no such repository" is taken for a first publish, anything it can't tell stops the release. Docker Hub's API answers anyone the same 404 for a private repository, so for Docker Hub that means "not there, or private"; a private one is caught after the tag, when the assets run reads the image as anyone would and says to make it public. Images does the same on GitHub's runners before it builds (`tools/ci/registry-read.mjs`): only a repository the registry's API says isn't there counts as unpublished, and a refused read of one that is there stops the run. There Docker Hub's "not there, or private" is enough: the job is signed in to Docker Hub, so a repository of its own that was there would have answered, and nothing is built unless ghcr.io, asked with the job's token, has no such package either.

The first push creates each repository, which must then be public for anyone (and the assets run) to read it:

- **ghcr.io** creates the package private. After the tag's Images run: Packages, stayarrwhile, Package settings, Change visibility, Public (web only). Then run the release command again: the assets run checks that anyone can read it, and it picks up from the tag.
- **Docker Hub** creates it with the account's default visibility. Create `stayarrwhile/stayarrwhile` as a public repository on Docker Hub before the first release, or set it public after the tag's Images run, the same way.

### The `registries` Environment

The Docker Hub secrets live only in an Environment called `registries`, so that only runs on main and on a release's tag can ever read them, whatever a workflow file on another branch says. The two jobs of `images.yml` that publish (Images, and Images (latest)) name it, and `tools/ci/workflow-guards.mjs` fails any other job that reads those secrets. A `v*` tag reaches them too, so only an org admin may create one (the repo's rules, `tools/ci/go-public.mjs`), and Images stops before it signs in anywhere unless main holds the tag's commit. In the repo's Settings, as it is set up:

1. **Environments → `registries`**.
2. **Deployment branches and tags → Selected branches and tags**: the branch rule `main` and the tag rule `v*`. Reviewers and the wait timer are off: a release's tag push must publish without anyone clicking.
3. **Environment secrets**: `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`.
4. **Secrets and variables → Actions → Repository secrets**: neither of them, so the Environment's are the only ones.

The Nightly's call of `images.yml` runs those same jobs, which take the Environment's secrets (GitHub gives a called workflow's job the secrets of the Environment it names).

## 1. The release's pull request

1. Make the branch from main: `git switch -c work/release-vX.Y.Z origin/main`.
2. Write, and commit:
   - `docs/release-notes-X.Y.Z.md`: the full notes.
   - `docs/releases/vX.Y.Z/notes.md`: the GitHub release's text. It starts with the link to the full notes, pinned to the release's tag, then a blank line:

     ```markdown
     **Before you upgrade, read the [full release notes](https://github.com/StayArrwhile/StayArrwhile/blob/vX.Y.Z/docs/release-notes-X.Y.Z.md): what changes on its own, and everything else in this release.**
     ```

     The release page shows only this text, so the link is how anyone upgrading from it finds what the release changes on its own. The release command checks it: `-Prepare`, a rehearsal and the release stop without it. Then just **Added** and **Fixed**, one short plain line for each public issue the release closes, ending with its number, for example `Requests from Overseerr download only what was asked for. (#12)`. Every issue in the release's milestone appears once, and a fix with no public issue gets no line. Check the coverage with `gh issue list --milestone vX.Y.Z --state all`. Install steps live only in the README.
   - When the interface changed, the pictures: `tools\media.ps1` for the release notes' screens, `tools\media.ps1 -Showcase` for the README's (see [tools/showcase/README.md](../tools/showcase/README.md)). Look at every picture for anything personal before committing.
3. Run `powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Prepare`. It writes the version everywhere it's named (the Makefile, the image's build argument, the API description, the bug form, the Windows bundle's examples), commits that, pushes, and opens the pull request.
4. It merges when its checks pass, like any pull request. main's rules have no exception for releases.

## 2. The release

On main, pulled, once the merge's own CI run on main has passed:

```powershell
powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Summary "a few words for the tag"
```

It takes about two hours, almost all of it waiting for GitHub. Each step prints `==>`, and each check `ok` or why it stopped.

| Step | Where | What it does | It stops when |
|---|---|---|---|
| 1. Checks | here | `gh` is signed in; Docker runs (for the signing); nothing is uncommitted; HEAD is main and equals the remote; the version is in the Makefile, the Dockerfile and the API description; both notes exist, and the GitHub release's text starts with the link to the full notes at the release's tag; the tag is new (or an earlier run's, below); the previous release (the newest earlier version with a published release: one given up after its tag is passed over; `-Previous` names another); the private folder. Before a new tag: `PUBLISH_IMAGES` is `true`; the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` are there (their names, the repo's or the `registries` Environment's); neither registry has the version yet, and each answers a read without a sign-in, or its own API says its repository isn't there yet (the first publish, above). Picking up at an older commit (main moved on), the Nightly that passed it must still be there: a Nightly can only be started on main's newest commit. | Any of them isn't so. |
| 2. Secret scan | here | Looks for each key from the private folder in every commit since the previous release, and learns the owner's details for the privacy check. | A key is found (it names the file, which key by number and the commit, never the key). |
| 3. CI on GitHub | GitHub | CI's run on this exact commit as a push to main (Quick, and Full with its base image and every part: a documentation-only Full, which skips them, never stands in for them; nor does a work branch pushed at the same commit) and the Nightly (everything, and the stress run) must both have passed. If no Nightly has run on it, it starts one and waits. When the commit is documentation only by its own run (a README or ROADMAP merge after the release's), its Quick must have passed, and Full's verdict is the newest commit before it on main whose run ran Full: that Full must have passed with every part, and all that changed since must be documentation by CI's own classifier (`tools/ci/changes.mjs`, run here with Node). The Nightly and the candidate still run everything on the commit itself. There is no way round this step. | Either failed, or isn't there, or something other than documentation changed since the last Full. |
| 4. The candidate | GitHub's runners, then here | Starts the Release workflow's **candidate** on main (or uses one that already passed on this commit with the same inputs, which the run's name shows) and waits for it: the image built from the commit, the smoke test (version, tools, healthy, not root, the web app, setup, the schema, a restart, no ERROR lines), a fresh install from its bundle, an upgrade from the previous release's bundle (downloaded from its GitHub release and checked against its signed checksums; installed as the owner runs it, so it must ask nothing), and the security checks with the Nightly's code scans. Then, here, the privacy check on the candidate's files and the image's binary and config. Nothing is public yet: the tag can't be moved once pushed, so whatever can fail, fails here. | The run fails (its link is printed), or the privacy check finds something. |
| 5. The tag | here, then GitHub | Pushes the annotated tag (only the tag). Whether it landed is the remote's answer (`git ls-remote`), not `git push`'s. That starts Actions → Images, which builds linux/amd64 and linux/arm64, runs each, signs them keyless and publishes them to Docker Hub and ghcr.io as `vX.Y.Z` and `X.Y.Z` only: `X.Y` and `latest` wait for the owner to publish the release (section 3). The command waits for it. | Images fails. |
| 6. The assets | GitHub's runners | Starts the Release workflow's **assets** on the tag and waits for it: the digest read from both registries as anyone would (the same in each), the image says this commit, its keyless signature was made by `images.yml` at this tag (in at least one registry; in the other, a copy signed by `images.yml` on main is accepted, below); `deploy/windows/build-bundle.ps1 -ImageRef` from that exact digest makes `stayarrwhile-vX.Y.Z-windows-amd64.zip`, whose `install.cmd` downloads the image by its digest (Docker Hub, then ghcr.io), and `…-offline.zip`, which holds it; the smoke test on the published image, a fresh install from each zip (the small one must download the image by its digest, the offline one must load its own file), the upgrade, the security checks and their report (inside both zips and beside them, with the SBOMs), and "By the numbers". The files go into the run's `release-vX.Y.Z` artifact with `release.json`: the digest, each file's SHA-256 and size, the numbers and the checks that passed. | The run fails. |
| 7. The files | here | Downloads them into `dist\`; each must have the SHA-256 the run recorded, with nothing missing or extra; both zips' `bundle.json` and the digest file must name the digest that both registries hold for the tag, read here over HTTPS without signing in; and the privacy check on every file (zips opened) and the image's binary and config. | Any of them doesn't hold. |
| 8. Signing | here | `SHA256SUMS` of everything that ships, signed with the project's key, offline. | The key is missing, or the signature doesn't check with `deploy\cosign.pub`. |
| 9. The draft | GitHub | A draft pre-release, "StayArrwhile vX.Y.Z - [Alpha]", with `docs/releases/vX.Y.Z/notes.md` and every file, then checked to hold them all. Nothing anyone pulls by name has moved yet: `latest` and `X.Y` still name the previous release. | `gh` fails (run it again, below). |

The summary lists every file with its size and SHA-256 (for `assets.txt`), the measurements for the README, the runs' links, every check that passed, and the time each step took. Each run's page on GitHub has its own summary too.

### Rehearsing

```powershell
powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Rehearse
```

From any branch whose version and notes are in place, pushed (the runners build what GitHub has). It starts two runs on that branch and publishes nothing: the Release workflow's **rehearsal** under `vX.Y.Z-rehearsal` (the candidate, then the assets with the candidate standing in for the published image, from a throwaway registry inside the runner), and Images' **dry run** (both platforms, arm64 under emulation, pushed to a throwaway registry and signed with a throwaway key, published again with the same digest, and `X.Y` and `latest` moved as a published release moves them). Here it checks the files and their privacy as a release does; CI's verdicts are reported rather than required, and the draft release's command is printed rather than run. `-SkipSigning` leaves the checksums unsigned (and needs no Docker). Nothing is kept here.

Either run can be started by hand too: Actions → Release → Run workflow (stage "rehearsal", a version ending in `-rehearsal`), and Actions → Images → Run workflow with "Dry run" ticked.

### If it stops

- **Before the tag is pushed:** nothing was published. Fix the cause and run it again. A candidate run that failed for a passing reason (GitHub, a registry, the network): use **Re-run failed jobs** on it, then run the command again; it reads the run's latest attempt. A cause in the code needs a fix in a pull request: the release is the commit after it. A run is used again only when its inputs are the release's (its name shows the version, the stage, the Nightly's run and the previous release), so one started by hand with others never stands in for it; to have the command start a run afresh instead of stopping on a failed one, cancel that run.
- **After the tag is pushed:** the tag stays (release tags can't be moved or deleted), and so do the files already in `dist\`. Run the same command again, on main: it sees the tag with no published release and picks up after step 4. If main has moved on since, it picks up at the tag's own commit (main must hold it), reading that commit's version, notes and checks, not main's. It needs the candidate run that passed on that commit before the tag (and checks its files' privacy again); it never starts a candidate after the tag, and if none passed it stops and says to release the next patch.
- **A version given up after its tag was pushed keeps its public image for good.** Images published `vX.Y.Z` and `X.Y.Z` to Docker Hub and ghcr.io when the tag was pushed, and a published release's image is never replaced or removed: anyone can still pull that version by name or digest. Nothing points `latest` or `X.Y` at it unless its release is published, so leave its draft unpublished (or delete the draft) and release the next patch, which replaces it as the newest release everyone gets.
- **If Images failed on the tag:** open that run (the command prints its link) and use **Re-run failed jobs** (Re-run all jobs if its publish job was skipped). It has to be that same run: its signature names `images.yml` at the tag, which the assets run checks, while Run workflow by hand is main's and won't pass. When the re-run has passed, run the release command again. If the cause is in the tagged code itself, a re-run can't fix it: release the next patch. Images never rebuilds a release that is already published: running it again only copies the image to a registry that lacks it, and a registry it can't read stops it rather than counting as "not published". If the tag's run published to one registry only and can't be re-run, Run workflow on main with the tag (not "latest") copies the same digest to the other and signs it there with main's identity: the assets run accepts that signature on a registry whose digest is the one the tag's run signed in the other.
- **If the assets run failed:** **Re-run failed jobs** on it for a passing cause, then run the command again. A cause in the tagged code: release the next patch.
- **If making the draft failed:** run the command again. A draft that was made is finished, not made twice: its title and notes are set again and every file is uploaded again (`--clobber`).
- **If the published image itself is wrong:** release the next patch. Until the draft is published, `latest` and `X.Y` still name the previous release, so nobody pulling by name gets it: delete the draft rather than publish it. If it was published, point them back at the previous release meanwhile: Actions → Images → Run workflow, on main, with the previous tag and "latest" ticked. That run publishes nothing; main's own `tools/ci/publish-images.mjs` checks the signature and moves the two tags (an older tag's copy of it may lack `--follow`).

## 3. After publishing

1. **The owner** checks the draft on GitHub (the notes, the files, the sizes) and publishes it. Publishing starts Actions → Images on the published release: its "Images (latest)" job checks the signature on the digest `vX.Y.Z` names, then points `X.Y` and `latest` at that same digest (nothing is built or signed again). Check that it passed. It only moves them forward: publishing an older draft late leaves them on the newer release.
2. **The after-release pull request**, `work/after-vX.Y.Z`:
   - `README.md`: the version badge, the install file names and image examples (search for the previous version), "What it doesn't do yet", and "By the numbers" from the summary;
   - `ROADMAP.md`, "⛵ The course ahead": the release's row becomes ✅ Docked, the next queued one ⚓ (or 🔨 when it's being built), with any change of order. Keep the symbol-and-word legend;
   - `docs/THIRD-PARTY.md`, rebuilt from the release's SBOMs;
   - `docs/releases/vX.Y.Z/assets.txt`: the summary's list of files, sizes and SHA-256;
   - the pictures, if they were retaken: copy them to `docs/assets/showcase/`.
   Check every changed file and picture for personal details (192.0.2.x, `//nas/share/Media` and `C:\Users\you` are the examples to use) and that every link and picture resolves on GitHub.
3. **The update address.** Installs whose update check reads a version file (a gist holding `{"version": "vX.Y.Z"}`) learn of the release once it says the new version: `gh api -X PATCH gists/<id> -f "files[stayarrwhile-version.json][content]={\"version\": \"vX.Y.Z\"}"`, then read the raw file back. Only a published release moves it. The update check reads this repo's releases from v0.7.1, and this step goes.

## What it never touches

The real install (the container and volumes named `stayarrwhile`, port 6262, `C:\StayArrwhile`), the media share and the old \*arr apps: nothing is installed on the release PC at all. The runners' test installs are named `stayarr-rel-…`, on free ports on 127.0.0.1, with an empty Docker volume in place of the share, and their owner account has a random password that exists only while the run lasts.

## Checking a release

```sh
cosign verify-blob --key deploy/cosign.pub --bundle stayarrwhile-vX.Y.Z-windows-amd64-SHA256SUMS.txt.sigstore.json \
  --insecure-ignore-tlog=true stayarrwhile-vX.Y.Z-windows-amd64-SHA256SUMS.txt
sha256sum -c --ignore-missing stayarrwhile-vX.Y.Z-windows-amd64-SHA256SUMS.txt
cosign verify docker.io/stayarrwhile/stayarrwhile:vX.Y.Z \
  --certificate-identity-regexp '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The identity is `images.yml` in this repo, run on main or on a release's tag, never on another branch.
