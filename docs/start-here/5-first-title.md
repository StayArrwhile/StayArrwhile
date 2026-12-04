# 5 · Your first title

**In short:** add a film, and StayArrwhile does the rest: it searches your indexers, picks the best release for its quality profile, sends it to your download client, imports it into the library with a tidy name, fetches subtitles and tells your media server. At the end, the film is in Plex or Jellyfin, and you've seen each step on the way.

## Steps

1. Press <kbd>Ctrl</kbd> <kbd>K</kbd> (<kbd>⌘</kbd> <kbd>K</kbd> on a Mac), or the search button in the top bar, and type a film's title.
2. Under the films that aren't in your library, choose the right one. The preview beside the list (or the next screen, on a phone) shows its poster, year and description, so you can tell a remake from the original.
3. Press **Add**. One press adds it with the quality profile set in **The bridge · Profiles · Defaults** and starts looking for it straight away. The arrow beside Add opens the choices first: the profile, the folder, and whether to search now.
4. Watch it travel. Home's **harbour board** and **Activity** show each step:
   - **○ Waiting:** searching, or waiting for a release that fits;
   - **◐ At sea:** downloading, with how far it's got;
   - **◐ Unloading:** being imported, renamed and filed;
   - then the card's line says **Docked** and when ("Docked today 09:05 · 2160p"): it's in the library. A better copy that replaced it says **Upgraded**.
5. Open the film's page. **Your copy** says what the file is in plain words: resolution, source, audio, languages and size. Press **Play** to watch it in Plex or Jellyfin.

Series and music work the same way: a series asks which seasons to get, and an artist which albums to follow.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| It stays **○ Waiting** | No release fits the profile yet, or the film isn't out | On the film's page, **Releases** · **Search now** lists every release found and why each was or wasn't chosen |
| **▲ Delayed** | The download stalled (no seeders, say) | The card says why. The autopilot can rescue stuck downloads by itself: The bridge · Autopilot, Off, Ask me or Automatic |
| Activity · **Needs you** has a held-up import | StayArrwhile wasn't sure which film the file is, or can't reach the folder | The card has the fix in place: pick the match, or add the path mapping |
| Docked, but not in Plex or Jellyfin | The media server's library isn't matched to the root folder | Match it in The bridge · Connections. See [Connect your stack](4-connect.md) |
| A search finds nothing at all | No indexers, or all of them resting | The search's note names any indexer that didn't answer; The bridge · Indexers shows each one's health |

## For experts

- **Quality profiles and custom formats** are on The bridge · Profiles, with TRaSH-guide names; nine default profiles ship ready to use. A manual search scores each release against the film's profile and shows the verdict.
- **Grab one by hand:** each row of the Releases tab has **Grab**, and a rejected one has **Override**, for when you know better.
- **Upgrades** happen by themselves until the profile's cutoff is met; the film's page says "cutoff met" once it is.
- **The household** asks for titles from Discover or search; you approve them in Requests (or let accounts be approved at once), and **Me too** joins someone else's ask.
- **Coming up** shows the next seven days of films, episodes and albums, with storm warnings before trouble.

## Related

- Before: [4 · Connect your stack](4-connect.md)
- [Start here](README.md): all five pages
- [Compared with the six-app stack](../../README.md#compared-with-the-six-app-stack): everything else it does
