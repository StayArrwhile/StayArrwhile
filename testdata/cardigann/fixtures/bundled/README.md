Synthetic responses for six bundled Prowlarr/Indexers definitions (YTS,
The Pirate Bay, LimeTorrents, 1337x, kickasstorrents.to, EZTV), written by
hand in the shape those sites answer. Nothing here was recorded from a
real site; the tests serve them with httptest and never contact a tracker.

`1337x/` keeps the site's results-table shape, including the size cell
that repeats the seeders in a span (`21.4 GB<span class="seeds">29</span>`),
with the demo library's titles and made-up hashes.

`kickasstorrents-to/` follows the site's results table (a front page
archived on 22 Nov 2026 and a results page from 2019, read for their shape
only): the size cell padded with spaces after a `data-size` attribute, one
with a no-break space before the unit and one with the unit in a span.
`eztv/` has one row whose size cell is missing, so the definition's
default (`512 MB`) stands in for it.

`ext-to/` holds synthetic pages for StayArrwhile's own EXT definition
(`internal/indexers/cardigann/own/ext-to.yml`), in the structure the site
published itself on GitHub (see `own/NOTICE.md`), with the demo library's
titles and made-up hashes. Nothing was recorded from ext.to.

`rutracker/` holds synthetic pages for StayArrwhile's own RuTracker
definition (`internal/indexers/cardigann/own/rutracker.yml`), in the
structure of TorrentPier, the forum software the site runs: the sign-in
form, its captcha answer, the signed-in index and the tracker search
results. Every name, topic, user and number is invented, and nothing was
recorded from the site; the tests serve them in windows-1251, as the site
does.
