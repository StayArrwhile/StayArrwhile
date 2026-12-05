# StayArrwhile v0.1.1 (pre-release)

v0.1.1 is a fix release on top of [v0.1.0](release-notes-0.1.0.md). It is still a pre-release for real-world testing on the owner's own setup, not 1.0. The v0.1.0 notes still apply in full: what replaces what, moving over from the *arr apps, and the known limits.

## Fixed

- **qBittorrent 5.2 and later now connect.**
  - **The cause:** qBittorrent 5.2.0 renamed its sign-in cookie from `SID` to `QBT_SID_<port>`, for example `QBT_SID_8888`. StayArrwhile only kept a cookie called `SID`. So the sign-in itself worked, but every request after it was refused, and Settings · Connections wrongly said the user name or password was wrong.
  - **The fix:** StayArrwhile now keeps the session cookie under whichever name qBittorrent sends, and it still works with qBittorrent 4.x up to 5.1.
  - **A clearer error:** if qBittorrent accepts the password but sends no session at all, StayArrwhile says so instead of blaming the password.

## Added

- **A Windows bundle for Docker Desktop.** `deploy/windows/build-bundle.ps1` packs the release into one zip. On the other PC, `install.cmd` installs or upgrades it: it loads the image, mounts the media share over SMB, and checks the share read-only before starting. See [deploy/windows/README.md](../deploy/windows/README.md).

## Upgrading from v0.1.0

- **With the Windows bundle:** run the new bundle's `install.cmd`. It keeps your settings and restarts StayArrwhile on v0.1.1.
- **With Compose:** load the new image, then run `docker compose up -d`.
- **The database:** v0.1.1 doesn't change it. StayArrwhile still takes a "Before v0.1.1 (was v0.1.0)" backup when it first starts, as it does on every version change.
