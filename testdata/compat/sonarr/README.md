# Sonarr v3 contract: LunaSea's requests

`lunasea.json` lists the Sonarr v3 requests the LunaSea app makes (paths,
query parameters, `?apikey=` authentication) and the response fields its
models parse, read from LunaSea's source (`lunasea/lib/api/sonarr` in
https://github.com/JagandeepBrar/lunasea, branch `master`; the project
was archived on 3 April 2025). LunaSea's Dart fields are all nullable, so
the `shapes` list the fields Sonarr always sends that LunaSea reads.

`internal/app/sonarr_test.go` (`TestSonarrCompatLunaSea`) replays every
request against StayArrwhile's `/sonarr/api/v3` with the API key as LunaSea
sends it, checks each response has those fields (nested series, episode,
quality and statistics objects included) and LunaSea's enum values, and
checks the series list, calendar and queue against the library.

nzb360 is closed source, so its requests can't be read; it uses the same
public Sonarr v3 endpoints. No real app is contacted from tests.

To point LunaSea at StayArrwhile, use `http://<host>:6262/sonarr` as the
Sonarr host and StayArrwhile's API key (Settings · General).
