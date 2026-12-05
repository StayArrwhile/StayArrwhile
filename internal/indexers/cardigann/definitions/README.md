# Bundled Cardigann definitions

The YAML files in this folder are built into StayArrwhile as the "bundled
snapshot": 558 definitions from Prowlarr/Indexers at a pinned commit. See
NOTICE.md for the source, licence and attribution. StayArrwhile's own
definitions (sites neither Prowlarr nor Jackett has, such as EXT) are in
`../own`, built in the same way.

Definitions in `/config/definitions` are loaded as well, and win when they
share an id. After changing files there, press "Reload definitions" on
Settings · Indexers.

The engine's own fixture definitions (synthetic sites, used by the
checklist tests) live in `testdata/cardigann/definitions`.
