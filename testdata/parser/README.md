# Parser corpus

One JSON object per line: `{"title": "...", "kind": "film|tv|any", "expected": {...}, "src": "...", "fn": "..."}`.
Only the fields present in `expected` are checked (`internal/parser/corpus_test.go`).
Titles compare as clean titles (case, punctuation and articles ignored), as the
library matches them. `languagesInclude` checks that each listed language is
present; `languages` checks the exact set. `fn` runs one part of the parser on
its own, as the upstream test did: `languages` (the language parser only) or
`seriesName` (Sonarr's `ParseSeriesName`, which falls back to the whole name).

The corpus only grows: never edit a case to match the parser; fix the parser
(or, if the case was wrong, explain why in the commit).

| File | Source |
|---|---|
| `stayarr.jsonl` | Hand-written cases from the design fixtures (invented titles). |
| `tv.jsonl` | Phase 4 hand-written series cases from the fixtures: multi-episode, daily, anime absolute, season packs, multi-season packs, specials and proper/repack. `TestTVCorpusCoverage` counts every category across the corpus. |
| `upscaled.jsonl` | Upscaled and frame-interpolated releases (`upscaled`, `interpolated`): public release names, invented ones, and near-misses that must not match (the word in a film's title, "Not Upscaled", a film shot at a high frame rate, live TV at 50 fps). Also WBDL, a misspelt WEB-DL. |
| `quality_words.jsonl` | Words that aren't what they look like: a word of a film's, a series' or an episode's title read as a revision ("The Proper Film", "REAL STEEL", "Proper Manors", "A Proper Send Off"), and the file names those titles' files take, a release group called UHD read as 2160p, and names that give no source, so their quality is a guess (`sourceGuessed`). |
| `generated_film.jsonl`, `generated_tv.jsonl` | `go run ./internal/parser/corpusgen`: names assembled from parts with known meaning, so expectations come from construction, not from the parser. |
| `radarr.jsonl` | Radarr's parser tests (`src/NzbDrone.Core.Test/ParserTests/*.cs`, commit `c482b32`, 17 Nov 2026), extracted by `tools/corpus/extract-arr.mjs`. |
| `sonarr.jsonl` | Sonarr's parser tests (same folder, commit `51a2412`, 16 Nov 2026), extracted the same way. |

## Regenerating the Sonarr/Radarr cases

The extractor reads the C# test files as text (it never builds or runs them).
Each `[TestCase(...)]` becomes one line whose expectations come from the test
method it feeds (the `MAP` in the script); methods it doesn't map, and
commented-out cases (upstream disabled those because they fail there too), are
skipped. A sparse clone of just the test folder is enough:

```bash
git clone --depth 1 --filter=blob:none --sparse https://github.com/Radarr/Radarr.git
git -C Radarr sparse-checkout set src/NzbDrone.Core.Test/ParserTests
node tools/corpus/extract-arr.mjs radarr Radarr/src/NzbDrone.Core.Test/ParserTests > testdata/parser/radarr.jsonl
```

Sonarr is the same with `sonarr` and `Sonarr/...`.

The episode patterns (`internal/parser/episode_patterns.go`) are generated from
Sonarr's `Parser.cs` and `ParserCommon.cs` by `tools/corpus/port-sonarr-patterns.mjs`.

## Attribution

The test cases in `radarr.jsonl` and `sonarr.jsonl` are taken from Radarr's
and Sonarr's test suites, © Radarr and Sonarr contributors, licensed under
GPL-3.0 (https://github.com/Radarr/Radarr, https://github.com/Sonarr/Sonarr).
The parser's patterns are ported from their parsers (`Parser.cs`,
`ParserCommon.cs`, `QualityParser.cs`, `LanguageParser.cs`,
`ReleaseGroupParser.cs`), under the same licence. StayArrwhile is GPL-3.0 for
this reason (see `docs/PRODUCT.md`, "Licence note"). Films follow Radarr's
rules and episodes Sonarr's; StayArrwhile's own additions (language words
upstream misses, NORDiC, MULTi implying English, film titles without a year)
are marked in the code.
