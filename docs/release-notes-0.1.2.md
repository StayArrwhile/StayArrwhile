# StayArrwhile v0.1.2 (pre-release)

v0.1.2 finishes the qBittorrent 5.2 fix that [v0.1.1](release-notes-0.1.1.md) started. It is still a pre-release for real-world testing on the owner's own setup, not 1.0. The [v0.1.0 notes](release-notes-0.1.0.md) still apply in full.

## Fixed

- **qBittorrent 5.2 and later now accept a correct password.**
  - **What 5.2.0 changed:** besides renaming the session cookie (fixed in v0.1.1), qBittorrent 5.2.0 changed how it answers a sign-in:

    | | Up to 5.1 | From 5.2.0 |
    |---|---|---|
    | Correct password | `200 Ok.` | `204 No Content`, no body |
    | Wrong password | `200 Fails.` | `401 Unauthorized` |

  - **Why v0.1.1 still failed:** StayArrwhile still waited for "Ok.", so it read the empty 204 as a refusal and reported "qBittorrent refused the username or password" even with the right one.
  - **The fix:** StayArrwhile now accepts both old and new answers. Wrong passwords say so on old and new versions, and a ban after too many failures still says "banned".
  - **The test fake** now answers sign-ins the way qBittorrent 5.2 does, and the tests cover 5.1 and 5.2 side by side. The v0.1.1 client fails those tests with the same message the owner saw.

## Upgrading from v0.1.0 or v0.1.1

- **With the Windows bundle:** run the new bundle's `install.cmd`. It keeps your settings and restarts StayArrwhile on v0.1.2.
- **The database:** v0.1.2 doesn't change it. A "Before v0.1.2" backup is still taken when it first starts.
- **Connecting qBittorrent:** in Settings · Connections, use the address qBittorrent's Web UI actually listens on. If its Web UI is bound to the PC's LAN address, for example `192.0.2.50`, then `host.docker.internal` is refused, so use the LAN address.
