# 3 · First run

**In short:** the first time you open StayArrwhile, a setup wizard walks you through six steps. Only the first, your owner account, is needed now; every other step can be skipped and finished later. At the end you're signed in as the owner, on your Home page.

## Steps

1. Open **`http://localhost:6262`** (or your server's address and port). A new install starts the wizard by itself.
2. **Welcome:** create your **owner account**, with a username and a password. This is the one account that can change everything, so keep the password somewhere safe.
3. **Media server:** connect **Plex** or **Jellyfin**, where you'll watch things. You can skip this and do it on [page 4](4-connect.md).
4. **Download clients:** connect **qBittorrent** or **SABnzbd**. Each one is tested before it's saved. You can skip this too.
5. **Bring your library** *(optional)*: point it at your existing Radarr, Sonarr, Lidarr, Prowlarr, Bazarr or Seerr. It scans them, shows a dry run of what would come across, and asks before doing anything. The old apps are only read from, never written to.
6. **Paths and naming:** pick your root folders (`/media/Movies`, `/media/TV`, `/media/Music` from [page 2](2-folders.md)) and how files are named. The defaults name files the way Radarr and Sonarr do.
7. **Ready:** you're in. When it asks, add your free **TMDB API key** (from [themoviedb.org](https://www.themoviedb.org/settings/api)): it fills in the posters, titles and descriptions. It's checked when you save it.

Everything the wizard set lives on **The bridge**, behind the ship's wheel at the top right.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| The sign-in page, not the wizard | Setup's first step was already done | Sign in with the owner account. The wizard's other steps are on The bridge |
| A folder in step 6 isn't writable | The share's user can only read | See [Your folders](2-folders.md#if-it-doesnt-work) |
| No posters, or Discover is empty | No TMDB key, or a wrong one | Add or fix it in The bridge · General · Metadata |
| Bring your library can't reach an app | A wrong address or API key, or the app is stopped | Each app's card says what failed. API keys are under Settings → General in each app |
| You forgot the owner password | There's no reset on the web page, on purpose | On the machine itself: `docker exec -it stayarrwhile stayarrwhile reset-owner`, then choose your own under Account |

## For experts

- **Bring your library** can run again later, at `http://<your-host>:6262/import`. Your old apps can keep running alongside for as long as you like; once the import is done, stopping them is safe.
- **Household accounts** are made in The bridge · People: **Invite user**, or let them sign in with Plex or Jellyfin, and choose which pages they see. Kids accounts keep a certificate limit.
- **The API key** for other apps (phone apps, Recyclarr, request tools) is in The bridge · General. See [Plays well with others](../../README.md#plays-well-with-others).
- **Backups** run daily at 03:00 and before every upgrade; The bridge · System lists them, with restore.

## Related

- Before: [2 · Your folders](2-folders.md)
- Next: [4 · Connect your stack](4-connect.md)
- [Forgot the owner password?](../../README.md#forgot-the-owner-password)
