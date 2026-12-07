# 1 · Install

**In short:** StayArrwhile is one Docker container. On Windows, an installer sets it up for you; on any other Docker host, you start it with the bundle's compose file and Docker downloads the image. At the end, StayArrwhile is running and its page opens at `http://localhost:6262`.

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

### On any other Docker host

1. Unzip the bundle:
   ```sh
   unzip stayarrwhile-<version>-windows-amd64.zip -d stayarrwhile
   cd stayarrwhile
   ```
   No internet on the host? Unzip the offline zip instead (64-bit x86 only), and load its image: `docker load -i stayarrwhile-<version>-windows-amd64.tar.gz`.
2. Make a `.env` file beside `docker-compose.yml`, and a volume for your media (change `/srv/media` to your own folder):
   ```sh
   mkdir -p backups
   printf 'STAYARR_IMAGE=stayarrwhile/stayarrwhile:<version>\nSTAYARR_BACKUPS_DIR=./backups\nTZ=Europe/London\n' > .env
   docker volume create --driver local --opt type=none --opt o=bind --opt device=/srv/media stayarrwhile-media
   ```
   With the offline zip, the image you loaded is `stayarrwhile:<version>`: use `STAYARR_IMAGE=stayarrwhile:<version>` instead.
3. Start it. The first start downloads the image (about 73 MB), unless you loaded it from the offline zip:
   ```sh
   docker compose -p stayarrwhile --env-file .env up -d
   ```
4. Run `docker ps` until it shows `healthy` (about 30 seconds), then open `http://<your-host>:6262`.

## If it doesn't work

| What you see | Usually because | The fix |
|---|---|---|
| The installer says Docker isn't running | Docker Desktop hasn't finished starting | Wait for Docker Desktop to say it's running, then double-click `install.cmd` again |
| "Docker could not open the share" | A wrong user name or password, or an older NAS | Try the share in File Explorer with the same user name and password. For an older NAS, run `install.cmd -Reconfigure -SmbVersion 2.1` |
| Nothing on port 6262 | The container isn't healthy yet, or the port is taken | `docker ps` shows `healthy` about 30 s after the start. Pick another port with `install.cmd -Reconfigure`, or `STAYARR_HOST_PORT` in `.env` |
| Other devices can't open the page | Windows Firewall | Allow Docker Desktop through the firewall on private networks, or open TCP port 6262 |
| StayArrwhile never becomes healthy | Something failed at start | The installer prints the last log lines; `docker logs stayarrwhile` shows the rest |

## For experts

- **Where things live:** the database, its encryption key, logs and the artwork cache are in the Docker volume `stayarrwhile-config`; backups go to the folder you chose (`C:\StayArrwhile\backups` on Windows); the installer's answers are in `C:\StayArrwhile\.env`. `docker-compose.yml` is replaced on every upgrade, so change `.env` instead.
- **Changing your answers later:** `install.cmd -Reconfigure` asks again (share, password, port, time zone, downloads folder).
- **Health:** the container's health check asks `/api/v1/health`, which answers `200` once the server and its database are up. Point a reverse proxy's probe at the same path.
- **The container** runs as user `1000`, listens on `6262` for the web app and every API, and keeps to about 50 MB of memory at rest (the bundle caps it at 512 MB).
- **Upgrading** is the same steps with the new bundle: the installer sees the old install, asks nothing, and StayArrwhile takes a backup before any database change. See [Upgrade](../../README.md#upgrade).

## Related

- Next: [2 · Your folders](2-folders.md)
- [Before you start](../../README.md#before-you-start): what you need, and what's good to have
- [Check a download](../../README.md#check-a-download)
