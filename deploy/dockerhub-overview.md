# StayArrwhile

![StayArrwhile: a line-drawn sofa on a teal wave above the name in lowercase serif letters](https://raw.githubusercontent.com/StayArrwhile/StayArrwhile/main/docs/assets/hero.png)

One self-hosted app for films, series, music, indexers, subtitles and requests: an all-in-one replacement for the \*arr media stack. It finds, grabs, imports, renames, subtitles and organises your media; **Play** hands off to Plex or Jellyfin. Free and open source (GPL-3.0-or-later), with no telemetry. It's an alpha: back up your library folders first.

**Everything else, with pictures, is on GitHub:** [the README](https://github.com/StayArrwhile/StayArrwhile#readme) · [the install guide](https://github.com/StayArrwhile/StayArrwhile#install) · [Start here](https://github.com/StayArrwhile/StayArrwhile/blob/main/docs/start-here/README.md)

## Run it with Docker Compose

```yaml
services:
  stayarrwhile:
    image: stayarrwhile/stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    user: "1000:1000"      # the user that owns your media
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London     # your time zone
    volumes:
      - ./config:/config    # settings, database and backups: keep this folder
      - /srv/media:/media   # the folder that holds your Movies, TV and Music
    mem_limit: 512m
```

Run `docker compose up -d`, then open `http://<your-server>:6262`: the setup wizard asks you to create your owner account. Mount one folder that holds both your library and your finished downloads as `/media`, so imports can hardlink instead of copying. StayArrwhile runs as user `1000`, which needs to be able to write `./config` and your media folders (`sudo chown 1000:1000 config`).

## On Windows, or with Docker Desktop

Use the **Windows installer** from the [latest release](https://github.com/StayArrwhile/StayArrwhile/releases/latest): unzip it and double-click `install.cmd`. It asks for your media share, the port and your time zone, keeps the share's password in Docker, and downloads this image by its exact digest.

Docker Desktop's **Run** button on its own isn't enough: it keeps your settings in an unnamed volume that the next version's container won't use, and it can't reach a NAS share. Use the installer, or Compose as above.

## Tags

| Tag | What it is |
|---|---|
| `latest` | The newest release |
| `X.Y` | The newest release of that line |
| `vX.Y.Z` and `X.Y.Z` | Exactly that release: pin one to choose when you upgrade |

Every image is built for `linux/amd64` and `linux/arm64` (a Raspberry Pi 4 or 5 included). There is no nightly image until v1.0.0. The same images are on GitHub's registry as `ghcr.io/stayarrwhile/stayarrwhile`.

## Check the signature

Every image is signed with [Sigstore](https://www.sigstore.dev/) by the project's own workflow on GitHub, and carries an SBOM for each platform. With [cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

```sh
cosign verify stayarrwhile/stayarrwhile:latest \
  --certificate-identity-regexp '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Help

- Questions, bugs and ideas: [GitHub Issues](https://github.com/StayArrwhile/StayArrwhile/issues).
- A security problem: please don't open an issue; see the [security policy](https://github.com/StayArrwhile/StayArrwhile/blob/main/.github/SECURITY.md).
- What it talks to, and what it never sends: [the privacy promises](https://github.com/StayArrwhile/StayArrwhile/blob/main/PRIVACY.md).
