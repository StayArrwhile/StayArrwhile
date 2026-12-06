Synthetic responses for four bundled Prowlarr/Indexers definitions (YTS,
The Pirate Bay, LimeTorrents, 1337x), written by hand in the shape those
sites answer. Nothing here was recorded from a real site; the tests serve
them with httptest and never contact a tracker.

`1337x/` keeps the site's results-table shape, including the size cell
that repeats the seeders in a span (`21.4 GB<span class="seeds">29</span>`),
with the demo library's titles and made-up hashes.

`ext-to/` holds synthetic pages for StayArrwhile's own EXT definition
(`internal/indexers/cardigann/own/ext-to.yml`), in the structure the site
published itself on GitHub (see `own/NOTICE.md`), with the demo library's
titles and made-up hashes. Nothing was recorded from ext.to.
