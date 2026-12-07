# Notices and credits

StayArrwhile is © 2026 GREMLINX and contributors, free software under the GNU General Public License, version 3 or (at your option) any later version. The licence text is in [LICENSE](LICENSE).

StayArrwhile stands on other people's work. This file credits what is in this repository's source. [THIRD-PARTY.md](docs/THIRD-PARTY.md) lists everything a release ships (the Go modules, the web app's packages, the fonts, and the image's Alpine packages, ffmpeg and alass), each with its licence and licence text, built from the release's SBOMs.

## Ported from Sonarr, Radarr and Lidarr (GPL-3.0)

Parts of StayArrwhile's release-name parsing are ported from the \*arr projects, which are under the GNU General Public License v3.0. Their copyright stays with the Sonarr, Radarr and Lidarr contributors (https://github.com/Sonarr/Sonarr, https://github.com/Radarr/Radarr, https://github.com/Lidarr/Lidarr). Thank you.

| In this repository | Ported from |
|---|---|
| `internal/parser/parser.go` | Radarr's `ReportMovieTitleRegex` and the movie title parsing in Sonarr's and Radarr's `Parser.cs` |
| `internal/parser/episode.go` | Sonarr's `Parser.ParseTitle` and `ParseMatchCollection` |
| `internal/parser/episode_patterns.go` | Generated from Sonarr's `Parser.cs` and `ParserCommon.cs` (commit `51a2412`) by `tools/corpus/port-sonarr-patterns.mjs` |
| `internal/parser/quality.go`, `group.go`, `language.go` | Radarr's and Sonarr's `QualityParser.cs`, `ReleaseGroupParser.cs` and `LanguageParser.cs` |
| `internal/parser/music.go` | Lidarr's `ReportAlbumTitleRegex` family |
| `testdata/parser/radarr.jsonl`, `testdata/parser/sonarr.jsonl` | The test cases of Radarr's (commit `c482b32`) and Sonarr's (commit `51a2412`) parser tests, extracted by `tools/corpus/extract-arr.mjs` ([testdata/parser/README.md](testdata/parser/README.md)) |

StayArrwhile also answers the Radarr v3, Sonarr v3 and Prowlarr APIs so other apps can talk to it, and its importer reads the \*arr apps' APIs. Beyond the parts above, it shares no code with them.

## Cardigann indexer definitions (Prowlarr/Indexers, from Jackett)

[`indexer-definitions/`](indexer-definitions) holds 558 indexer definitions from the Prowlarr/Indexers project (https://github.com/Prowlarr/Indexers, commit `3c0b044b0b6b03e36c51dfe87b454e62a5d681a0`, folder `definitions/v11`), byte-for-byte unchanged. That repository has no licence file; its README says the definitions are synced, with some differences, from Jackett (https://github.com/Jackett/Jackett), whose licence is the GNU General Public License v2.0. The definitions keep their authors' terms; StayArrwhile makes no claim to them. They ship as their own files, with their own licence ([`indexer-definitions/LICENSE`](indexer-definitions/LICENSE), the GPL-2.0), beside the program rather than built into it: the Docker image has them in `/usr/share/stayarrwhile/indexer-definitions`, and StayArrwhile's Cardigann engine reads them from there as data. A definition placed in `/config/definitions` with the same id replaces one of them. The folder's [NOTICE.md](indexer-definitions/NOTICE.md) has the details. They are written and maintained by the contributors of Jackett and Prowlarr. Thank you.

The definitions in `internal/indexers/cardigann/own/` are StayArrwhile's own, under its licence, and built into the program.

## Fonts

- **Fraunces** (SIL Open Font License 1.1; © The Fraunces Project Authors, by Undercase Type): its outlines draw the wordmark in `docs/brand/`. The licence is in [docs/brand/Fraunces-OFL.txt](docs/brand/Fraunces-OFL.txt).
- The web app's four fonts (Archivo, Fraunces, Instrument Sans and IBM Plex Mono, all SIL Open Font License 1.1) come from the Fontsource packages at build time, with their licences; they are listed in THIRD-PARTY.md.

## Dependencies

The Go modules compiled into the program are under the MIT, BSD-3-Clause and Apache-2.0 licences, and SQLite (through `modernc.org/sqlite`) is in the public domain. The web app's packages are under the MIT, 0BSD and Unlicense licences, and its fonts under the SIL Open Font License 1.1. All are compatible with the GPL-3.0. Development tools (linters, test runners, the build tool chain) are not part of the program and keep their own licences. THIRD-PARTY.md has every one, with its licence text and notices (such as `gopkg.in/yaml.v3`'s).

## Services and data

- This product uses the TMDB API but is not endorsed or certified by TMDB. Film and series details and artwork come from themoviedb.org, with the user's own API key.
- Music details come from MusicBrainz (data under CC0) and the Cover Art Archive.
- The brand (the anchored sofa, the wordmark and the artwork in `docs/brand/`) and the reference screens in `docs/design/` are StayArrwhile's own.
