# StayArrwhile v0.4.2 (pre-release)

v0.4.2 is **the first build for friends**: the same app as v0.4.1, with generic defaults in the Windows bundle, two small fixes (the banner's slides, and indexer rests), and better clues for a CI test that failed once. The database doesn't change.

It is still a pre-release for testing on your own setup, not 1.0. The [v0.4.1](release-notes-0.4.1.md) and earlier notes still apply in full.

## Read this first: what changes on its own

Nothing, on an install that's already running. The installer reads your saved settings (`C:\StayArrwhile\.env`), so an upgrade asks no questions and keeps your share, port and time zone, as before.

## Generic defaults in the bundle (item 110)

- **A first install suggests nothing in particular.** The media folder question shows an example, `//nas/share/Media`: type your own NAS path (the `//server/share/folder` form). The share user name's example is `you`, or `NAS\you`.
- **The bundle's README and the music-lists script** use neutral examples: `192.0.2.10` for "this PC's address", `//nas/share/Media` for the share and `M:\Media\Movies` for a mapped drive.
- **Every release checks itself.** Before the checksums are signed, the release reads everything that ships (the bundle, opened; the security report; both SBOMs; the image's program and settings) and stops if it names a home-network address other than the examples in the app's connection forms, a Windows profile folder other than `C:\Users\you`, or one of the maintainer's own details. It says which file and line, never what it found.
- **The upgrade test runs the installer as you do,** without `-Unattended`, so a question it shouldn't ask fails the release.

## Fixed

- **The banner on Films and Series could land on the wrong slide (item 111).** Next then Previous in quick succession, while the first slide change was still moving, could end on Next's slide. It now always ends on the slide you asked for. A busy test machine showed it.
- **A replaced indexer could clear its successor's rest (item 109).** Delete an indexer and add another while a search is still out on the first, and the new one could take over the old one's answer: a success there cleared a rest the new indexer had asked for with a 429. Answers about an indexer that's gone are now dropped. Found while chasing one failed CI run, which it fits; that run couldn't be repeated, so the test now says what it saw if it fails again.

## Upgrading

Double-click `install.cmd` from the new bundle, as before. It backs up first if the database changes (it doesn't, in this release: the schema is the same as v0.4.1's).

## Checking the download

`SHA256SUMS` lists every file that ships, and `SHA256SUMS.sigstore.json` is its signature:

```
sha256sum -c stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt
cosign verify-blob --key cosign.pub --bundle stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt.sigstore.json --insecure-ignore-tlog=true stayarrwhile-v0.4.2-windows-amd64-SHA256SUMS.txt
```
