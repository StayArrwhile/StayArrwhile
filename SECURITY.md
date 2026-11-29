# Security

## Reporting a problem

If you find a way past StayArrwhile's sign-in, a way to read or change what you shouldn't, a secret that shows up somewhere, or anything else that could put someone's server at risk, **please tell me privately. Don't open an issue**: everyone invited to this repo can read issues.

- **Message me directly,** the way you'd usually reach me: in person, by text or chat. Say what you found, what version you're on, and how to make it happen.
- GitHub's private vulnerability reporting isn't available on a private repo. When StayArrwhile goes public, it will be switched on and this page will say so.

I'll reply as soon as I can, fix it in the next release, and say in its notes what changed (crediting you, if you'd like).

## Which versions

Only the latest release gets fixes. These are pre-releases, so please keep up to date.

## What each release is checked for

Every release comes with a security report (`stayarrwhile-<version>-security.md`) and two SBOMs (software bills of materials). Before a release ships, it passes:

- vulnerability checks on the Go and web dependencies (govulncheck, OSV-Scanner, npm audit), and on the image (Trivy: Alpine, ffmpeg, alass and the program);
- a secrets scan, and a scan of the Dockerfiles;
- an OWASP ZAP baseline scan of the running app;
- a test that a new install contacts nothing at all, and that a set-up one reaches only the services it was given;
- checks that it runs as a non-root user, on a read-only root filesystem, with every Linux capability dropped.

A finding fails the release unless it's been reviewed and listed with a reason and an expiry date, and those are in the report.

## Keeping your install safe

- Give each person in the house their own account (Settings · People) rather than sharing the owner's.
- If you open it to the internet, put it behind a reverse proxy with HTTPS, or reach it over a VPN or Tailscale instead.
- API keys and passwords you give it are stored encrypted, and hidden in its logs and in exported settings.
- [Check each download](README.md#check-a-download) against the signed checksums.
