# StayArrwhile v0.2.4 (pre-release): the phone pass

v0.2.4 makes StayArrwhile comfortable on a phone. The owner tried v0.2.3 on an Android phone and sent screenshots of six places where things overlapped, ran off the screen or were too small to tap, and said "a lot of areas need some fixing". So this release fixes those six, then goes through every page at three phone widths (360, 390 and 430 px), a phone held sideways (844 × 390), and a tablet (768 and 1024 px). It adds checks that fail the build if a page ever scrolls sideways, has two controls on top of each other, or has a control too small to tap on a phone.

It is still a pre-release for testing on the owner's own setup, not 1.0. The notes for [v0.2.3](release-notes-0.2.3.md), [v0.2.2](release-notes-0.2.2.md), [v0.2.1](release-notes-0.2.1.md), [v0.2.0](release-notes-0.2.0.md), [v0.1.4](release-notes-0.1.4.md), [v0.1.3](release-notes-0.1.3.md) and [v0.1.0](release-notes-0.1.0.md) still apply in full.

No database change (the schema stays at 14). Nothing changes on a computer screen except where it says so below.

## The six places from the owner's phone

- **Films and Series banner.** *Before:* the row of dots under the banner sat on top of the "Play on Plex" button's words, and Pause, ‹ and › covered the Details button. Ten dots at a tappable size don't fit across a phone, so they wrapped onto the slide. *Now:* on a phone the controls sit in their own bar under the banner, and the dots become "3 of 10". Swiping and ‹ › still move between slides. From 640 px wide the dots are back, over the slide as before. The same goes for Discover's spotlight and the Overview's caption.
- **A film's History.** *Before:* the release-name column was squeezed to one character wide, so the name ran down the screen a letter at a time. *Now:* on a phone each entry stacks: the date, the status chip and the quality on one line, then the full release name underneath, wrapping normally.
- **The Forecast.** *Before:* the 7-day grid showed only two days at a time, the Lane column took a third of the screen, and the cards wrapped their words one or two to a line ("▲ no release date · kept as it is" took three lines). *Now:* on a phone the week is an **agenda**. Each day is a heading ("TODAY 20 Nov · 1 arrival"), its arrivals are full-width cards with the lane (Series, Films, Music) as a small label, and a quiet day is one line, "Nothing due". The grid is unchanged from 640 px.
- **Discover's poster rows.** *Before:* "Play on Plex" and "Add" almost touched, the buttons were wider than their posters and ran into the next one, one was cut off at the screen's edge, and the buttons were all different widths. *Now:* each button is exactly as wide as its poster, its words wrap if they must, and there are 12 px between posters.
- **The tab bar icons.** *Before:* a stopwatch for Home, a compass for Discover, a bookmark for Requests and a calendar for Coming up. *Now:* the owner's pick, "Clean classic": a **house**, **sparkles**, an **inbox** and a **calendar with a day marked**, drawn in the app's own line, brass for the page you're on. The sidebar on a bigger screen shows the same four icons next to Overview, Discover, Requests and Forecast.
- **The "20+" after a Discover row's title** ("Because you have Blade Runner 2099 20+"). It counted the posters loaded so far, with "+" for more to come, and it read like an age rating. It's gone.

## Everywhere else on a phone

- **Filters fold into one button.** *Before:* on Films, Series and Music the filters (status, title, profile, quality, genre, sort and view) took a whole phone screen before the first poster. *Now:* there is one **Filters** button (brass, with a count, when filters are on) and a **Clear** button beside it. Filters opens a sheet from the bottom with the same controls, full width and easy to tap, **Clear all**, and a button that says what you'll get ("Show 42 films"). The filters stay set when the sheet closes; Escape closes it and puts you back on the button.
- **Two posters a row.** *Before:* Films and Series showed one 176 px poster per row with half the screen empty beside it (the Films page was 140,000 px long). *Now:* two posters a row, sized to fill the width.
- **The Search button on a wanted poster** sat over the poster's title on a phone. It now sits in the poster's top corner.
- **Everything you tap is at least 44 × 44 px on a phone**, with at least 8 px between neighbours. Before, hundreds of buttons, links and fields across the app were 40 px or smaller on a phone: the quality-profile ladder's tick boxes and arrows, the switches, the steppers, the naming-token chips, the sort buttons in table headings, the names in the Requests table, the settings tabs, and more. From 640 px wide they keep their 40 px size.
- **Quality profiles on a phone.** *Before:* the ladder's quality names were squeezed to three letters, and the custom-format names ran down the screen a word at a time. *Now:* a ladder row puts Set cutoff on its own line when it needs to, and each custom format has its name on the first line and its score, Edit and Delete underneath. The three score fields stack.
- **No more sideways scrolling.** *Before:* System (584 px wide on a 390 px phone), Settings · Indexers and Settings · Media management could be pushed wider than the screen by a long folder path. *Now:* long paths wrap.
- **The phone's own bars.** *Before:* the tab bar sat under the iPhone's home bar and Android's gesture bar. *Now:* it sits above them, and pages leave room for it.
- **Weekday buttons, chips and tabs** have 8 px between them on a phone (they had 4 or 6).

## On a tablet and a computer

- **Three text fields were 19 px tall** (the TMDB key under Settings · General, a new root folder under Media management, and the artist search in Add an artist). They were meant to stretch across their row and instead collapsed. They're 44 px again.
- **The quota steppers** on a household member's page were squeezed to 37 px wide on a narrow window. They stay 40.
- **A root folder's "Writable · hardlinks OK"** could push Media management wider than a 1024 px window. It wraps now.

## Also fixed

- **Storm warnings could appear late.** The check that raises them shared its workers with metadata refreshes. Right after an *arr import, all four were busy refreshing artists from MusicBrainz (one request a second), so a 4K film added then got its "4K unlikely day one" warning only when one came free: 5.5 s later in the tests, and it could be longer while a big import is still refreshing. The check now has a worker of its own; the warning appeared 21 ms after the film was added. (It showed up as an end-to-end test that failed now and then.)
- **A page could miss a change made while it was loading.** Pages update live from a stream of events, and after a lost connection they fetch again. On the first connection they didn't, so anything that changed between a page's first fetch and the stream opening stayed out of date until the next change. Pages now refresh once when the stream first opens, too.

## New checks

- **Phone guards in the end-to-end tests.** Every page, as the owner and as a household member, at 360 and 390 px, must have no sideways scroll, no two visible controls overlapping, every control at least 44 × 44 px and no two closer than 8 px. Exceptions are few and written down in DESIGN-SYSTEM §8: a link inside a sentence, a control inside its own label, and the Search button laid over its own wanted poster. Any of these failing fails CI.
- **An audit you can run** (`E2E_AUDIT=<folder>`) takes every page at all six sizes and writes a report of anything the guards would catch. For this release it is clean at every phone width; from 640 px it lists only the text links left as they are (below) and joined controls 4 px apart, such as a ladder row's ↑ and ↓.

## README screenshots, one command

- `tools\media.ps1` (or `make media`) builds the app, runs the test suite on the demo fixtures (invented titles, people and servers only; nothing real is contacted) and saves the Overview, Discover, the Forecast, a film and a strip of three phone screens as WebP into `docs/brand/readme/screens/`. The README has a new **A look around** section with them. It runs again for each release (docs/releasing.md).

## Not changed, on purpose

- **The Forecast grid on a phone held sideways (844 × 390) and on a tablet** still scrolls sideways inside its own frame: the agenda is for screens under 640 px.
- **Text links on a computer screen** (a title in a table, a name, a heading's link) keep their size from the design. They meet the WCAG 2.2 AA minimum of 24 px; the 40 px rule applies to buttons and fields there, as before.
- **Long lists stay long.** Films (412 titles) and the 559 indexer definitions are long pages on a phone; they load as you scroll.
