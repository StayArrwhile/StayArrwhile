# Torznab/Newznab and Prowlarr v1 contract

`clients.json` lists the requests other apps make when you add
StayArrwhile as an indexer (capabilities, the "test" search, id and title
searches, paging) and the Prowlarr v1 calls apps that read from Prowlarr
make. They were read from each app's request builder (Sonarr and Radarr's
`NewznabRequestGenerator`, Lidarr's, Prowlarr's generic Torznab and
Newznab), not captured from a live install: no real app is contacted from
tests.

`internal/app/feeds_test.go` (`TestFeedsContract`) replays every request
against StayArrwhile's feeds, parses each answer the way Sonarr's
`TorznabRssParser`/`NewznabRssParser` do (namespaced attributes,
enclosures, RFC 1123 dates, errors), grabs a release through the feed's
download link, and checks the Prowlarr fields.

To add StayArrwhile to Sonarr or Radarr: Settings · Indexers · Torznab (or
Newznab), URL `http://<host>:6262/feeds/torrents` (or `/feeds/usenet`, or
`/feeds/{id}` for one indexer), API path `/api`, API key from
Settings · General.
