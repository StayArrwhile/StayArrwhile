# StayArrwhile v0.2.5 (pre-release)

v0.2.5 fixes **automatic searches that missed releases a manual search found**. The owner saw it on 25 Nov: a series search found only season packs and grabbed nothing, while the missing episodes were there to grab by hand, and a "Search wanted series" batch of 8 grabbed nothing at all. Their install was read (read-only) to find out why. There were two causes, plus four smaller problems around them, all fixed here. These are field notes items 47 to 52.

It is still a pre-release for testing on the owner's own setup, not 1.0. The [v0.2.4](release-notes-0.2.4.md), [v0.2.3](release-notes-0.2.3.md), [v0.2.2](release-notes-0.2.2.md), [v0.2.1](release-notes-0.2.1.md), [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) notes still apply in full.

Both causes have a test that reproduces the owner's case with fake indexers and a fake download client, and fails on v0.2.3.

## Fixed: a season pack search now falls back to single episodes

- **What happened:** half of season 1 was missing (4 of 8 episodes), so the season was searched as a pack. Every pack was rejected ("Cutoff already met: you have WEBDL-2160p"), because the four episodes already on disk were at the cutoff. Nothing then looked for the four missing episodes on their own.
- **Now:** when a pack search grabs or holds nothing for some of its episodes, StayArrwhile searches those episodes one by one in the same run and grabs the best singles. The job says so: "Season 1 as a pack (4 of 8 aired episodes missing), then 4 episodes one by one". Delay profiles still hold releases back as before.
- **Not changed:** a series set to wait for season packs still waits for them. A pack that is grabbed covers its episodes, so they aren't searched again. Films and albums never had this problem: each is one search for one item.

## Fixed: one slow answer no longer rests an indexer

- **What happened:** both TV indexers took too long on one query at the same moment. Each was put into a 5-minute rest after that single failure, so every later series in the batch skipped them, and the job said "Searched 8 wanted series · 0 grabbed". These indexers normally answer 91–92% of calls.
- **Now:** one or two failures in a row (no answer, a server error, a network error) show the indexer as **▲ Failing** with the error, and searches keep asking it. **The third failure in a row** rests it for 5 minutes, then 15, 45 and so on, as before. Any success resets the count.
- **Still at once:** "slow down" (429), a refused API key or sign-in, and a captcha still rest the indexer straight away. A failed grab does too.
- **Changed:** a "503 Service Unavailable" without a Retry-After header now counts as a server error, not as "slow down".

## Fixed: why the indexers ran out of time together

- **Waiting your turn no longer counts against the indexer.** StayArrwhile spaces out requests to each indexer (one a second). That wait used to count against the indexer's 20 seconds. Now each request gets its full 20 seconds from when it is actually sent. A request that couldn't even be sent in time is reported as "asked us to wait until …", not as a failure of the indexer.
- **A dead connection gets a second try.** StayArrwhile keeps connections to each site open between searches. A router, VPN or NAT can drop an idle connection without telling either end, and the next request on it then waits in silence until the time runs out. A request that gets no answer on a connection that sat idle for 15 seconds or more is now tried once on a new connection.
- **Measured:** three searches and an RSS sync at once, against two fake sites answering in 3 seconds like the real ones, finish in about 5 seconds (RSS in 6). Spacing requests out adds about 2 seconds, so it wasn't the cause on its own.

## New: the search note says when indexers were missed

- When an automatic search couldn't ask an indexer (resting, rate-limited, or at its hourly limit) or one failed, and nothing was grabbed, the job and the film's or series' search note now say so. For example: "searched 1 of 3 indexers · LimeTorrents resting until 17:33 · searching again at 17:34". It used to say just "Nothing found".
- **It is searched again on its own** once those indexers can be asked: half a minute after the rest ends, or 5 minutes after an error. For a series, only the episodes still missing are searched. You don't wait hours for the next missing search, and a search you start yourself isn't held back by one of these: they run after any other search.
- **At most 25 wait at once.** Past that, the note says which indexers were missed without promising a time, and the next missing search covers the rest. So an indexer back from a long rest isn't met by a pile of searches all at once.
- **The missing search says what it is doing** from the start: "Wanted episodes · 2 of 5 series · Undertow", then "Searching wanted albums", then "Wanted films · 3 of 20 · Kestrel". Before, it said nothing until it reached the films.

## Changed: "slow" means 5 seconds

- Public trackers answer in 3 to 5 seconds, so all of them showed **▲ Slow**, and the Indexers header warned about it. Slow now starts at 5 seconds (it was 1.5), and the header no longer warns just for slow. Slow still shows in the table with its symbol and word.
- A failing indexer counts as online in the header, as it is still searched.

## Clearer: FlareSolverr not running

- StayArrwhile asks a site directly first and only calls FlareSolverr when the page shows a browser check. So an indexer set to use FlareSolverr is still searched while FlareSolverr is down, as long as its site lets requests through.
- When a site does show a browser check and FlareSolverr isn't running, the search now says: "YTS needs FlareSolverr to get past the site's browser check, but FlareSolverr at http://… isn't answering (connection refused): start FlareSolverr, or check its address under Settings · Indexers."
- **System · Health** shows **FlareSolverr ▲ not answering**, with which indexers it affects and what to do. Nothing new contacts FlareSolverr to check on it.

## Upgrading

- No database change (the schema stays 14). Upgrade with the bundle's `install.cmd`, as before.
- An indexer that is resting when you upgrade rests until its time is up. The new rule applies from then on.
