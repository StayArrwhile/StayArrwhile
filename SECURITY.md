# Security

StayArrwhile runs on your own server, holds the keys to your indexers and download clients, and can rename and delete files in your library. A security problem in it can reach all of that, so reports are welcome and taken seriously.

## Reporting a vulnerability

If you find a way past the sign-in, a way for one account to see or change what it shouldn't, a secret that turns up where it shouldn't (a log, an export, an API answer), a way to make it read or write files outside its folders, or anything else that could put someone's server at risk, **please report it privately. Don't open a public issue.**

- **While this repository is private** (today), message the maintainer directly, the way you were invited: in person, by text or chat.
- **Once it's public**, use GitHub's private vulnerability reporting: [Report a vulnerability](https://github.com/StayArrwhile/StayArrwhile/security/advisories/new). Only you and the maintainer see the report.

Please include:

- the version (System · About) and how it's installed (the Windows bundle or a Docker host);
- what you found, and what someone could do with it;
- the steps to make it happen, as exact as you can;
- anything else that helps, such as a log excerpt or a proof of concept, with your own addresses, paths and names removed.

You don't need a fix or a full write-up. A clear description is enough.

## What happens next

| When | What |
|---|---|
| **Within 3 days** | A reply saying the report has arrived and is being looked at. |
| **Within 10 days** | A first assessment: whether it's a vulnerability, how serious it is, and which versions it affects. If it isn't one, why not. |
| **Within 30 days** | A fixed release, for most problems. A serious one gets its own patch release as soon as the fix is ready. If a fix needs longer, you'll hear why and when to expect it. |
| **With the fix** | A security notice that says what was fixed and which versions it affects, linked from the release notes. Once the repository is public, a GitHub security advisory too, with a CVE where one applies. |

You'll hear how it's going at each step, and you're welcome to ask. You'll be credited in the notice and the release notes by the name you choose, or not at all if you prefer.

**Disclosure.** Please give the fix a chance to ship before you tell anyone else: up to 90 days from your report, or less once a fixed release is out. If you think it's already being exploited, say so in the report and it will be treated as urgent.

**Good faith.** Testing your own install to find and report a problem is welcome. Please don't touch other people's servers or data, and don't run tests that could harm someone else's service, such as hammering an indexer.

## Which versions get fixes

Only the latest release. These are pre-releases, so please keep up to date: the app tells you when a new version is out.

## What each release is checked for

Every release comes with a security report (`stayarrwhile-<version>-security.md`) and two SBOMs (software bills of materials). Before a release ships, it passes:

- vulnerability checks on the Go and web dependencies (govulncheck, OSV-Scanner, npm audit), and on the image (Trivy: Alpine, ffmpeg, alass and the program);
- a secrets scan, and a scan of the Dockerfiles;
- an OWASP ZAP baseline scan of the running app;
- a test that a new install contacts nothing at all, and that a set-up one reaches only the services it was given;
- checks that it runs as a non-root user, on a read-only root filesystem, with every Linux capability dropped.

A finding fails the release unless it's been reviewed and listed with a reason and an expiry date, and those are in the report. Releases are signed: see [Check a download](README.md#check-a-download).

## Keeping your install safe

- Give each person in the house their own account (The bridge · People) rather than sharing the owner's.
- It's safest kept on your home network and reached from outside through Tailscale or another VPN. If it must face the internet, front it with HTTPS through a reverse proxy.
- API keys and passwords you give it are stored encrypted, and hidden in its logs and in exported settings.
- Backups hold the key that opens your saved passwords, so keep downloaded backups private.
- [Check each download](README.md#check-a-download) against the signed checksums.
