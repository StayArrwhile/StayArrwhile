# Indexer definitions: source, licence and attribution

The `.yml` files in this folder are indexer definitions from the
**Prowlarr/Indexers** project. They ship with StayArrwhile as their own
files, under their own licence, beside the program rather than built into
it: in the Docker image they are in `/usr/share/stayarrwhile/indexer-definitions`
(`STAYARR_INDEXER_DEFINITIONS`), and StayArrwhile reads them from there when
it starts.

| | |
|---|---|
| Source | https://github.com/Prowlarr/Indexers (the official repository) |
| Commit | `3c0b044b0b6b03e36c51dfe87b454e62a5d681a0` (master on 20 Nov 2026) |
| Folder | `definitions/v11` (the repository's `CURRENT_VERSION=11` schema) |
| Fetched | the commit's archive from `codeload.github.com/Prowlarr/Indexers/tar.gz/<commit>`, 20 Nov 2026 |
| Files | 558 of the 586 v11 definitions, byte-for-byte unchanged |

## Licence

- Prowlarr/Indexers has no licence file at this commit, and GitHub reports
  no licence for the repository.
- Its README says the definitions are, with some differences, synced from
  Jackett (https://github.com/Jackett/Jackett), whose licence is the GNU
  General Public License v2.0 (GPL-2.0).
- The definitions keep their original authors' terms. StayArrwhile makes
  no claim to them.
- [LICENSE](LICENSE) in this folder is the GPL-2.0, the licence of Jackett,
  which these definitions come from. It covers the files in this folder.
- StayArrwhile itself is GPL-3.0 (docs/PRODUCT.md, "Licence note"). The
  definitions are YAML data that StayArrwhile reads; they are kept apart
  from its code, in this folder, and are not built into the program.

## Attribution

The definitions are written and maintained by the contributors of Jackett
(https://github.com/Jackett/Jackett/graphs/contributors) and Prowlarr
(https://github.com/Prowlarr/Indexers/graphs/contributors). Thank you.

## What was left out

- **28 files from the v11 folder were not copied:**
  - `schema.json` (validation data).
  - 27 definitions whose every category is XXX. Adult content is a
    StayArrwhile non-goal (docs/PRODUCT.md). They are: bitporn,
    clearjav-api, dirtybytes-api, empornium, empornium2fa, femdomcult,
    happyfappy, happyfappy2fa, kamept, kinorun, mypornclub, nicept-api,
    nicept, opensharing, pornolab, pornorip, pornotorrent, proporno,
    pussytorrents, rintor, rintornet, sagmire, sosulki, sukebeinyaasi,
    torrent-pirat, xxxclub, xxxtor.
- **The next-schema folder (`definitions/v12`) was not taken.** It holds
  one definition.

## How they are used

- The files are data. Nothing from the download is executed.
  StayArrwhile's Cardigann engine parses them, renders their templates in
  Go's text/template, and runs their regexes with a match timeout.
- A definition in `/config/definitions` with the same id replaces the
  one from this folder.
- If this folder is missing, StayArrwhile says so in plain words, in the
  log and on Settings · Indexers, and the indexers that use one of these
  definitions can't search until it's back. Torznab and Newznab indexers
  don't need it.
- Tests never contact a site, and read a copy of this folder:
  - `TestBundledDefinitionsLoad` checks that every file loads.
  - `TestBundledRegexesCompile` checks that every regex compiles.
  - `TestShippedDefinitionsStandApart` checks this folder's licence and
    notice, and what happens without it.
  - YTS, The Pirate Bay and LimeTorrents run against synthetic responses
    in `testdata/cardigann/fixtures/bundled`.

To update the snapshot, fetch a newer commit of the same repository, copy
`definitions/v<CURRENT_VERSION>` the same way, and update the table above.

## StayArrwhile's own definitions

Definitions for sites neither Prowlarr/Indexers nor Jackett has live in
`internal/indexers/cardigann/own`, with their own NOTICE.md (EXT, ext.to,
since v0.3.1). They are StayArrwhile's, under its licence, and built into
the program: updating this snapshot leaves them alone.
