# 1 · Install

**In short:** StayArrwhile is one Docker container. On Windows, an installer sets it up for you; anywhere else, you save a compose file and start it, and Docker downloads the image. At the end, StayArrwhile is running and its page opens at `http://localhost:6262`.

You'll need Docker (Docker Desktop on Windows 10 or 11), a 64-bit machine (x86, or ARM such as a Raspberry Pi 4 or 5 on a Docker host) and about 1 GB of free disk. The full list is in [Before you start](../../README.md#before-you-start).

## Steps

### On Windows

1. Download `stayarrwhile-<version>-windows-amd64.zip` from the [latest release](../../../../releases). You can [check the download](../../README.md#check-a-download) first. It's small: the installer downloads StayArrwhile itself. No internet on this PC? Take `stayarrwhile-<version>-windows-amd64-offline.zip` instead, which carries the image.
2. Start **Docker Desktop** and wait until it says it's running.
3. Unzip the bundle anywhere, for example in Downloads.
4. Double-click **`install.cmd`**. It checks Docker, then downloads the image from Docker Hub (or GitHub's registry if Docker Hub doesn't answer) by the release's exact digest; from the offline zip, it checks the image file and loads it instead. Then it asks:
   - **your media folder**, as a network path that holds `Movies`, `TV` and `Music`, for example `//nas/share/Media`;
   - the **port** (6262) and your **time zone**;
   - the folder your download client saves **finished downloads** to, if it's on this PC (you can leave it empty: [page 2](2-folders.md) explains);
   - the share's **user name and password**, the same ones File Explorer uses. The password is kept only in a Docker volume, never in a file.
5. Wait for it to say StayArrwhile is healthy. It opens `http://localhost:6262` for you, and lists the addresses other devices on your network can use.

### With Docker Compose

On Linux, a NAS, Unraid or Docker Desktop: pick the compose file for where your media lives, save it as `docker-compose.yml` in a folder of its own, and start it.

#### Media on this machine

Change `/path/to/media` to the folder that holds your library and your finished downloads (on Windows, a folder such as `D:\Media`).

```yaml
services:
  stayarrwhile:
    image: stayarrwhile/stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London          # your time zone
    volumes:
      - config:/config           # settings, database and backups
      - /path/to/media:/media    # your library and finished downloads
    mem_limit: 512m

volumes:
  config:
    name: stayarrwhile-config
```

One folder for both lets imports hardlink instead of copying. StayArrwhile runs as user `1000`, which must be able to write that folder.

#### Media on a NAS share

Use this file for a share: Docker mounts it from the details below, so there's nothing to mount on the machine first, and it works on Docker Desktop too. Put your share's path in `device`.

```yaml
services:
  stayarrwhile:
    image: stayarrwhile/stayarrwhile:latest
    container_name: stayarrwhile
    restart: unless-stopped
    ports:
      - "6262:6262"
    environment:
      TZ: Europe/London          # your time zone
    volumes:
      - config:/config           # settings, database and backups
      - media:/media             # your NAS share
    mem_limit: 512m

volumes:
  config:
    name: stayarrwhile-config
  media:
    driver: local
    driver_opts:
      type: cifs
      device: //nas/share/Media  # the share that holds your Movies, TV and Music
      o: "username=${NAS_USER},password=${NAS_PASSWORD},vers=3.0,uid=1000,gid=1000,file_mode=0664,dir_mode=0775"
```

Then save the share's login, the one File Explorer or Finder uses, beside it in a file called `.env`:

```text
NAS_USER=your-share-user
NAS_PASSWORD=your-share-password
```

- **Keep `.env` to yourself:** it holds the password. A password with a comma in it won't work.
- **On Windows,** the [installer](#on-windows) can do all of this for you, and keeps the password in Docker instead of a file.

<sub>On Windows, save the files from Notepad as **All files**, so they don't end in `.txt`.</sub>

#### Start it

In a terminal, in the folder with `docker-compose.yml`:

```sh
docker compose up -d
```

The first start downloads the image (about 73 MB); with no internet on the host, use the offline bundle as the README's [Docker host steps](../../README.md#on-linux-a-nas-or-another-docker-host) show. Run `docker ps` until it shows `healthy` (about 30 seconds), then open `http://localhost:6262`, or `http://<your-host>:6262` from another machine.

#### Just trying it?

One command, with your media on this machine:

```sh
docker run -d --name stayarrwhile --restart unless-stopped -p 6262:6262 -v stayarrwhile-config:/config -v /path/to/media:/media stayarrwhile/stayarrwhile:latest
```

It uses the same `stayarrwhile-config` volume, so you can move to Compose later and keep everything. To update it: `docker pull stayarrwhile/stayarrwhile:latest`, then `docker rm -f stayarrwhile` and the same command.

Docker Desktop's own **Run** button keeps settings in a volume the next version won't use, so start it with this command instead.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| The installer says Docker isn't running | Docker Desktop hasn't finished starting | Wait for Docker Desktop to say it's running, then double-click `install.cmd` again |
| "Docker could not open the share" | A wrong user name or password, or an older NAS | Try the share in File Explorer with the same user name and password. For an older NAS, run `install.cmd -Reconfigure -SmbVersion 2.1` |
| Nothing on port 6262 | The container isn't healthy yet, or the port is taken | `docker ps` shows `healthy` about 30 s after the start. Pick another port with `install.cmd -Reconfigure`, or change the first `6262` under `ports:` in `docker-compose.yml` |
| Other devices can't open the page | Windows Firewall | Allow Docker Desktop through the firewall on private networks, or open TCP port 6262 |
| StayArrwhile never becomes healthy | Something failed at start | The installer prints the last log lines; `docker logs stayarrwhile` shows the rest |

## For experts

- **Where things live:** the database, its encryption key, logs and the artwork cache are in the Docker volume `stayarrwhile-config`; backups go to the folder you chose (`C:\StayArrwhile\backups` on Windows), or with Compose stay in that volume; the installer's answers are in `C:\StayArrwhile\.env`. The installer replaces its `docker-compose.yml` on every upgrade, so change `.env` instead.
- **Changing your answers later:** `install.cmd -Reconfigure` asks again (share, password, port, time zone, downloads folder).
- **Health:** the container's health check asks `/api/v1/health`, which answers `200` once the server and its database are up. Point a reverse proxy's probe at the same path.
- **The container** runs as user `1000`, listens on `6262` for the web app and every API, and keeps to about 50 MB of memory at rest (the bundle caps it at 512 MB).
- **Upgrading** with Compose is `docker compose pull`, then `docker compose up -d`. With the installer, it's the same steps with the new bundle: the installer sees the old install, asks nothing, and StayArrwhile takes a backup before any database change. See [Upgrade](../../README.md#upgrade).

## Related

- Next: [2 · Your folders](2-folders.md)
- [Before you start](../../README.md#before-you-start): what you need, and what's good to have
- [Check a download](../../README.md#check-a-download)
