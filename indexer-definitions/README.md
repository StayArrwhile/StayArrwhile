# Indexer definitions

The YAML files in this folder are the indexer definitions that ship with
StayArrwhile: 558 definitions from Prowlarr/Indexers at a pinned commit,
under their own licence ([LICENSE](LICENSE), the GPL-2.0). See
[NOTICE.md](NOTICE.md) for the source, licence and attribution.

They ship as their own files, beside the program, not built into it. The
Docker image has them in `/usr/share/stayarrwhile/indexer-definitions`. Run
any other way, StayArrwhile looks for `indexer-definitions` next to the
program, then in the folder it's started from (a checkout); set
`STAYARR_INDEXER_DEFINITIONS` to use another folder.

StayArrwhile's own definitions (sites neither Prowlarr nor Jackett has, such
as EXT) are in `internal/indexers/cardigann/own`, built into the program.

Definitions in `/config/definitions` are loaded as well, and win when they
share an id. After changing files there, press "Reload definitions" on
Settings · Indexers.

The engine's own fixture definitions (synthetic sites, used by the
checklist tests) live in `testdata/cardigann/definitions`.
