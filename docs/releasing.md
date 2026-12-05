# Cutting a release

One command cuts a release on the build PC (Windows, Docker Desktop, PowerShell). It replaces the hand-run steps used up to v0.2.2.

## What the build PC needs

All in the main checkout, none of it committed (`.dev\` and `secrets.txt` are git-ignored):

| File | What it's for |
|---|---|
| `secrets.txt`, `.dev\tmdb.key` | The keys the secret scan looks for in the new commits. |
| `.dev\cosign.key`, `.dev\cosign.password.dpapi` | The release signing key and its password, made once by the owner with `tools\signing-setup.ps1`. The public half is `deploy\cosign.pub`. |
| `.dev\owner-details.txt` | The privacy check's list (field notes item 110): one per line, the owner's details this PC can't learn by itself, such as the NAS share's path and name and the server's addresses. The check adds the Windows user name, every e-mail in the git history but the project's own, and this PC's home-network addresses itself. **A release stops at once if this file is missing.** |

## Before

1. **Bump the version** in the same commit as the last changes:
   - `Makefile`: `RELEASE := vX.Y.Z`
   - `deploy/Dockerfile`: both `ARG VERSION=vX.Y.Z`
   - `internal/api/openapi.yaml`: `info.version`
   - `deploy/windows/README.md` (the example names)

   This repo's `README.md` is the developer's guide and carries no version. The version badge and the install file names are in the public repo's README, and the roadmap in its `ROADMAP.md`, updated when the release is shared.
2. **Retake the screenshots** when the interface changed: `powershell -ExecutionPolicy Bypass -File tools\media.ps1` (or `make media`). It runs the e2e suite on the demo fixtures (invented titles and servers only, nothing real contacted) and writes `docs/brand/readme/screens/*.webp`, for the release notes; commit them with the release. Each should stay under about 400 KB.
   Then **the product page's pictures:** `powershell -ExecutionPolicy Bypass -File tools\media.ps1 -Showcase` (real posters on a throwaway showcase instance; needs `.dev\tmdb.key`; see [tools/showcase/README.md](../tools/showcase/README.md)). It writes `docs/brand/readme/showcase/*.webp`: stills under about 400 KB, clips under 3 MB. Look at every picture for anything personal before committing: they're copied to the public repo when the release is shared.
3. **Write `docs/release-notes-X.Y.Z.md`**, and move the shipped items and features out of `docs/field-notes.md` into a new "Released in vX.Y.Z" section at the top of the released sections in `docs/field-notes-archive.md`; update the roadmap table and "Where things stand" in `docs/field-notes.md`.
4. **Run CI's Nightly tier on the release commit** once it's on `main`: Actions, Nightly, Run workflow (or `gh workflow run nightly.yml --ref main`). Every push already runs Quick and Full (F35's tiers), but only the Nightly build covers everything a release needs (the 10k-library tests, the long runs and the timed budgets as well), and only it keeps the image `stayarrwhile-ci:<commit>` that the release command reuses. Without it the release command runs CI itself, from a clean clone, about 25 minutes more. By hand it's `make ci` (or `docker build -f deploy/ci.Dockerfile --progress=plain -t stayarrwhile-ci .`), from the main checkout or a clone, not from a linked worktree: CI reads git inside the build, and a worktree's `.git` is only a pointer. Run it on an otherwise idle PC: its race step takes 8 minutes alone and timed out at 20 while stress runs shared the machine (the limit is now 30).
5. **Optional, for a release that touches anything concurrent:** the stress run, `tools\stress\run.ps1` (see [hardening-0.2.3.md](hardening-0.2.3.md)).
6. **Rehearse**, from the branch, before merging:

   ```powershell
   powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Rehearse
   ```

   This does everything below except the push, under a throwaway tag (`vX.Y.Z-rehearsal`), and removes the tag, image and bundle again. Add `-SkipCi` to try the command itself without CI; a real release can't skip it.
7. **Merge into `main` and push.**

## The command

In the main checkout, on `main`:

```powershell
powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version vX.Y.Z -Summary "a few words for the tag"
```

It takes a few minutes when CI is already green for the commit (the rehearsal took 2 with the image layers cached), and about 25 more when it has to run CI first.

| Step | What it does | It stops when |
|---|---|---|
| Checks | Docker is running; nothing is uncommitted; HEAD is on `main` and equals `origin/main`; the tag is new, here and on the remote; the version is bumped in the Makefile, the Dockerfile and the API description; the release notes exist; the previous release's bundle is in `dist\`. | Any of them isn't so. |
| Secrets | Reads the keys in `secrets.txt` and `.dev\tmdb.key` and looks for each in every commit since the previous release. Then learns the owner's details for the privacy check below. | One is found. It names the file, which key (by number) and the commit, never the key. Or `.dev\owner-details.txt` is missing or empty. |
| CI | Asks the `stayarrwhile-ci` image which commit it was built from (a Nightly run on HEAD leaves it; Full's `stayarrwhile-ci-full` images don't count, as they skip the 10k tests, the long runs and the budgets). If that isn't HEAD, it runs CI now, from a clean clone of the commit. | CI fails, or the image still isn't from HEAD (a dirty build). |
| Tag | Creates the annotated tag on HEAD. | |
| Build | Checks the tag out into a clean worktree and runs `deploy\windows\build-bundle.ps1` there: the image `stayarrwhile:vX.Y.Z` and `dist\stayarrwhile-vX.Y.Z-windows-amd64.zip`. | The build fails, or the bundle doesn't say this tag and commit. |
| Smoke test | Runs the image under a throwaway name and port: version, bundled tools, healthy, not root, the web app, first-run setup, the schema number, a restart, no ERROR lines in the log. | Any check fails. |
| Fresh install | Runs the new bundle's `install.ps1` with `-LocalMediaForTest`, creates an owner, checks the version and schema. | Any check fails. |
| Upgrade | Installs the previous release from its own bundle, creates an owner, then runs the new bundle's `install.ps1` over it the way the owner does (no `-Unattended`, in a non-interactive PowerShell, so any question fails it): the same owner signs in, the version and schema are the new ones, a pre-update backup exists, and a second run says "Already on". | Any check fails. |
| Security (F27) | CI's code scans, gitleaks, Trivy, the SBOMs, ZAP and the egress test, judged by `tools/secreport`; the report and SBOMs go beside the bundle and into it. | An open finding. |
| Privacy (item 110) | `tools\security\bundle-pii.ps1` reads everything that ships (the zip, opened; the report; the SBOMs; the image's binary and config) for the owner's details, any 192.168 address (the app's examples use 192.0.2.x), and any `C:\Users\<name>` but `C:\Users\you`. Tested by `bundle-pii.test.ps1`. | One is found. It prints file:line and which rule, never the value. |
| Sign | Writes `SHA256SUMS` of everything that ships and signs it with the project's cosign key. | The key is missing, or the signature doesn't check. |
| Push | Pushes the tag, and only the tag. | |
| Summary | The zip's path, size and SHA-256, and every check that passed. | |
| Clean-up | Removes its test containers, volumes, networks, folders and the worktree. | |

If it stops before the push, it also removes the tag, the image and the bundle it made, so you can fix the cause and run it again.

## What it leaves, and what it never touches

- **Left:** the tag (pushed), the image `stayarrwhile:vX.Y.Z`, and the bundle folder and zip in `dist\`.
- **Never touched:** the real install (the container and volumes named `stayarrwhile`, port 6262, `C:\StayArrwhile`), the media share, the old *arr apps, and the update gist. Its test installs are named `stayarr-rel-…`, use free ports on 127.0.0.1 and an empty Docker volume in place of the share, and their owner account has a random password that only exists while the command runs.

## After

- **The update gist** (`stayarrwhile-version.json`) is bumped when the release is shared (field notes F4), and only then.
- **Installing on the server** is the bundle's `install.cmd`, as in [install.md](install.md).
