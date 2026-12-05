# Making a release

A release is one pull request, one command, and the owner's check of the draft. The command runs on the release PC: Windows with Docker Desktop, PowerShell, Node, Go, and `gh` signed in as a maintainer of this repo.

| | Who | What |
|---|---|---|
| 1 | a maintainer | The release's pull request: the notes, then `tools\release.ps1 -Version vX.Y.Z -Prepare` writes the version and opens it. It merges like any pull request. |
| 2 | the release PC | `tools\release.ps1 -Version vX.Y.Z`: CI's verdicts, a candidate tested before anything is public, the tag, the published image, the Windows zips tested from that exact image, the signed checksums, a draft release. |
| 3 | the owner | Checks the draft on GitHub and publishes it. Then the after-release pull request. |

## What the release PC needs

- **A checkout of this repo.** The zips go to its `dist\` folder (git-ignored).
- **`gh` signed in** (`gh auth login`) as someone who can push tags here.
- **The private folder**: a folder outside any repo that holds what no repo may:

  | File | What it's for |
  |---|---|
  | `.dev\cosign.key`, `.dev\cosign.password.dpapi` | The key that signs every release's `SHA256SUMS`, and its password, made once with `tools\signing-setup.ps1`. The password is protected with Windows DPAPI, so only that Windows account on that PC can use it: the signing happens there. The public half is `deploy\cosign.pub`. |
  | `secrets.txt`, `.dev\tmdb.key` | Optional: keys the secret scan looks for in the commits since the last release. With neither, create an empty `secrets.txt` to say there are none. |

  Tell the command where it is in one of three ways: `-PrivateDir <folder>`, the environment variable `STAYARR_PRIVATE_DIR`, or the folder on the first line of `.dev\private-dir.txt` in the checkout. Without one, it stops and says so.
- **`.dev\owner-details.txt`** in the checkout: the privacy check's list, one per line, of the details this PC can't learn by itself (a NAS share's name, a server's address). The check adds the Windows user name, the e-mails in the history and this PC's home-network addresses itself. The release stops if the file is missing.
- **Docker Hub and GitHub's registry** are set up once (the `PUBLISH_IMAGES` variable, and the `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` secrets). The first release that publishes an image needs one web-only step after the image exists: the package on GitHub (Packages, stayarrwhile, Package settings) set to public. The command checks that anyone can read it and says so if not.

## 1. The release's pull request

1. Make the branch from main: `git switch -c work/release-vX.Y.Z origin/main`.
2. Write, and commit:
   - `docs/release-notes-X.Y.Z.md`: the full notes.
   - `release/vX.Y.Z/notes.md`: the GitHub release's text, just **Added** and **Fixed**, one short plain line for each public issue the release closes, ending with its number, for example `Requests from Overseerr download only what was asked for. (#12)`. Every issue in the release's milestone appears once, and a fix with no public issue gets no line. Check the coverage with `gh issue list --milestone vX.Y.Z --state all`. Install steps live only in the README.
   - When the interface changed, the pictures: `tools\media.ps1` for the release notes' screens, `tools\media.ps1 -Showcase` for the README's (see [tools/showcase/README.md](../tools/showcase/README.md)). Look at every picture for anything personal before committing.
3. Run `powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Prepare`. It writes the version everywhere it's named (the Makefile, the image's build argument, the API description, the bug form, the Windows bundle's examples), commits that, pushes, and opens the pull request.
4. It merges when its checks pass, like any pull request. main's rules have no exception for releases.

## 2. The release

On main, pulled, once the merge's own CI run on main has passed:

```powershell
powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Summary "a few words for the tag"
```

It takes about an hour or two, most of it waiting for GitHub. Each step prints `==>`, and each check `ok` or why it stopped.

| Step | What it does | It stops when |
|---|---|---|
| 1. Checks | Docker runs; `gh` is signed in; nothing is uncommitted; HEAD is main and equals the remote; the version is in the Makefile, the Dockerfile and the API description; both notes exist; the tag is new; the previous release; the private folder. | Any of them isn't so. |
| 2. Secret scan | Looks for each key from the private folder in every commit since the previous release, and learns the owner's details for the privacy check. | A key is found (it names the file, which key by number and the commit, never the key). |
| 3. CI on GitHub | CI's run on this exact commit as a push to main (Quick, and Full with its base image and every part: a documentation-only Full, which skips them, never counts; nor does a work branch pushed at the same commit) and the Nightly (everything, and the stress run) must both have passed. If no Nightly has run on it, it starts one and waits. It downloads the Nightly's code scans for the security report. There is no way round this step. | Either failed, or isn't there. |
| 4. The candidate | Builds the image (amd64) here from a clean checkout of the commit, then: the smoke test (version, tools, healthy, not root, the web app, setup, the schema, a restart, no ERROR lines), a fresh install from its bundle, an upgrade from the previous release's bundle (as the owner runs it: it must ask nothing), the security checks (gitleaks, Trivy, the SBOMs, ZAP, the egress test, judged by `tools/secreport`) and the privacy check. Nothing is public yet: the tag can't be moved once pushed, so whatever can fail, fails here. | Any check fails. |
| 5. The tag | Pushes the annotated tag (only the tag). That starts Actions → Images, which builds linux/amd64 and linux/arm64, runs each, signs them keyless and publishes them to Docker Hub and ghcr.io as `vX.Y.Z` and `X.Y.Z` only: `X.Y` and `latest` wait for the owner to publish the release (section 3). The command waits for it, reads the digest from both registries (the same, and readable by anyone), checks the image says this commit, and checks its signature was made by `images.yml` at this tag. | Images fails, or a check doesn't hold. |
| 6. The zips | `deploy\windows\build-bundle.ps1 -ImageRef` from that exact digest: `stayarrwhile-vX.Y.Z-windows-amd64.zip`, whose `install.cmd` downloads the image by its digest (Docker Hub, then ghcr.io), and `…-offline.zip`, which holds it. | The bundle doesn't name this tag, commit and digest. |
| 7. The image released is the image tested | The smoke test on the published image; a fresh install from each zip (the small one must download the image by its digest, the offline one must load its own file); the upgrade from the previous release; the security checks and the privacy check on everything that ships. "By the numbers" is measured on the same image. | Any check fails. |
| 8. Signing | `SHA256SUMS` of everything that ships, signed with the project's key, offline, on this PC. | The key is missing, or the signature doesn't check with `deploy\cosign.pub`. |
| 9. The draft | A draft pre-release on GitHub, "StayArrwhile vX.Y.Z - [Alpha]", with `release/vX.Y.Z/notes.md` and every file. Nothing anyone pulls by name has moved yet: `latest` and `X.Y` still name the previous release. | |

The summary lists every file with its size and SHA-256 (for `assets.txt`), the measurements for the README, every check that passed, and the time each step took.

The heavy Docker steps take the build PC's lock (`tools\ci\pc-lock.mjs`), so they never run beside another e2e or media run; it is given back while the command waits for GitHub.

### Rehearsing

```powershell
powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Rehearse
```

From any branch whose version and notes are in place (a local commit is enough: nothing is pushed). It runs every step under `vX.Y.Z-rehearsal`, but publishes nothing: no tag, the image (both platforms, arm64 under emulation, as Images builds it) goes to a throwaway registry on this PC instead of Docker Hub and ghcr.io, where `X.Y` and `latest` are then moved as a published release moves them; `Actions → Images → Run workflow` with "Dry run" rehearses the publishing itself on GitHub's runners, CI's verdicts are reported rather than required, and the draft release's command is printed rather than run. `-SkipSigning` leaves the checksums unsigned. Everything it made is removed at the end.

### If it stops

- **Before the tag is pushed:** nothing was published. The tag, images and zips it made are removed. Fix the cause and run it again.
- **After the tag is pushed:** the tag stays (release tags can't be moved or deleted). Run the same command again: it sees the tag on this commit with no release yet and picks up from step 5 (the candidate already passed). Images never rebuilds a release that is already published; running it again only copies the image to a registry that lacks it.
- **If Images failed on the tag:** open that run (the command prints its link) and use **Re-run failed jobs** (Re-run all jobs if its publish job was skipped). It has to be that same run: its signature names `images.yml` at the tag, which step 5 checks, while Run workflow by hand is main's and won't pass. When the re-run has passed, run the release command again: it reads the run's latest attempt and carries on. If the cause is in the tagged code itself, a re-run can't fix it: release the next patch.
- **If the published image itself is wrong:** release the next patch. Until the draft is published, `latest` and `X.Y` still name the previous release, so nobody pulling by name gets it: delete the draft rather than publish it. If it was published, point them back at the previous release meanwhile: Actions → Images → Run workflow, on main, with the previous tag and "latest" ticked.

## 3. After publishing

1. **The owner** checks the draft on GitHub (the notes, the files, the sizes) and publishes it. Publishing starts Actions → Images on the published release: its "Images (latest)" job checks the signature on the digest `vX.Y.Z` names, then points `X.Y` and `latest` at that same digest (nothing is built or signed again). Check that it passed. It only moves them forward: publishing an older draft late leaves them on the newer release.
2. **The after-release pull request**, `work/after-vX.Y.Z`:
   - `README.md`: the version badge, the install file names and image examples (search for the previous version), "What it doesn't do yet", and "By the numbers" from the summary;
   - `ROADMAP.md`, "⛵ The course ahead": the release's row becomes ✅ Docked, the next queued one ⚓ (or 🔨 when it's being built), with any change of order. Keep the symbol-and-word legend;
   - `THIRD-PARTY.md`, rebuilt from the release's SBOMs;
   - `release/vX.Y.Z/assets.txt`: the summary's list of files, sizes and SHA-256;
   - the pictures, if they were retaken: copy them to `assets/showcase/`.
   Check every changed file and picture for personal details (192.0.2.x, `//nas/share/Media` and `C:\Users\you` are the examples to use) and that every link and picture resolves on GitHub.
3. **The update address.** Installs whose update check reads a version file (a gist holding `{"version": "vX.Y.Z"}`) learn of the release once it says the new version: `gh api -X PATCH gists/<id> -f "files[stayarrwhile-version.json][content]={\"version\": \"vX.Y.Z\"}"`, then read the raw file back. Only a published release moves it. The update check reads this repo's releases from v0.7.1, and this step goes.

## What it never touches

The real install (the container and volumes named `stayarrwhile`, port 6262, `C:\StayArrwhile`), the media share and the old \*arr apps. Its test installs are named `stayarr-rel-…`, on free ports on 127.0.0.1, with an empty Docker volume in place of the share, and their owner account has a random password that exists only while the command runs.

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
