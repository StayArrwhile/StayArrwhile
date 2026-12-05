# Backups, restore and upgrades

## What a backup holds

Each backup is one zip file in `/config/backups`:

| File in the zip | |
|---|---|
| `stayarrwhile.db` | a consistent copy of the database, taken while StayArrwhile runs (SQLite `VACUUM INTO`) |
| `secret.key` | the key that opens the passwords and API keys stored in the database |
| `config.yaml` | when you have one |
| `settings.json` | the settings, readable, with every secret shown only as `••••` and its last four characters |
| `manifest.json` | when and why it was taken, the version and database schema, and a row count and checksum for every table |

Your media files, the artwork cache and the logs are not in it: media is yours to back up, artwork comes back from TMDB, and logs are rotated.

**Treat a backup like a password file.** It holds the key that opens your indexer, client and media-server credentials. Only the owner can download, restore or delete backups; admins can see the list.

## Kinds and how many are kept

| Kind | When | Kept |
|---|---|---|
| Scheduled | daily at 03:00 (Settings · General · scheduler: every day, 2 days or week) | the newest N (System · Backups · Keep, default 14) |
| Manual | System · **Back up now** | the newest N, counted separately |
| Before update | automatically, when a new version starts on an older database, **before** any migration changes it | the newest 5 |
| Safety | automatically, just before a restore replaces everything | the newest 5 |
| Uploaded | a file you uploaded to restore from | the newest 5 |

System · Health warns when the last backup failed or backups are overdue.

## Copy backups off the box

A backup in `/config/backups` doesn't survive the disk that holds `/config`. Copy them elsewhere: **Download** on System · Backups, or a scheduled copy of the folder:

```bash
rsync -a /srv/stayarrwhile/config/backups/ nas:/backups/stayarrwhile/
```

## Restore

On a running install (owner only): System · Backups · **Restore** on the backup you want, tick "I understand everything here is replaced", **Restore and restart**. StayArrwhile then:

1. checks the file: the database's checksum, SQLite's integrity check, and every table's rows and checksum against the manifest; a backup from a newer version (a newer database schema) is refused;
2. takes a **safety backup** of the current state, so you can go back;
3. restarts in place (a few seconds) and swaps the backup in before the database opens. If the restored database doesn't open, the previous files are put back.

Sign in again with the owner password the backup was taken with. System · Health shows "Restored from a backup" with its date until the next restart.

### Onto a new or wiped machine

1. Start the new container with an empty `/config` (and your `/media`).
2. First-run setup opens. Instead of creating an owner, upload the backup: `POST /api/v1/system/backups/upload` accepts the zip while no owner exists, then `POST /api/v1/system/backups/<name>/restore` with `{"confirm": "<name>"}`. For example:

   ```bash
   curl -X POST -H 'Content-Type: application/zip' -H 'Origin: http://<host>:6262' \
        --data-binary @stayarrwhile-20261120-030000-scheduled.zip http://<host>:6262/api/v1/system/backups/upload
   # the answer names the stored file, e.g. stayarrwhile-20261121-101500-uploaded.zip
   curl -X POST -H 'Content-Type: application/json' -H 'Origin: http://<host>:6262' \
        -d '{"confirm":"stayarrwhile-20261121-101500-uploaded.zip"}' \
        http://<host>:6262/api/v1/system/backups/stayarrwhile-20261121-101500-uploaded.zip/restore
   ```

   Or create a throwaway owner, then use System · Backups · Upload a backup to restore.
3. The install restarts as it was: library, history, settings, users, and the key, so stored passwords work.

If the media paths differ on the new machine, change the root folders in Settings · Media management afterwards; nothing is moved.

The phase 9 test `TestBackupWipeRestore` does exactly this on a synthetic library (2,500 films, a TMDB key, an indexer and a client): back up, delete the whole config folder, restore into a fresh install, and compare every table's rows and checksums.

## Upgrading

StayArrwhile never updates itself. To upgrade the container:

```bash
make docker                                   # or load the new image you built elsewhere
docker compose -f deploy/docker-compose.yml up -d
```

On the first start of a new version:

- a **Before update** backup is taken before the database is migrated (System · Backups shows it, e.g. "Before v0.2.0 (was v0.1.0)");
- migrations run (they only ever move forward);
- if the backup can't be written while a migration is pending (for example, the `/config` disk is full), StayArrwhile **refuses to start** and says so in its log, rather than change the database without a way back.

Optional: turn on the update check (Settings · General · Updates) and give it a releases address (a GitHub "latest release" API URL or a JSON file with a `version`). It reads that one address once a day and System shows when a newer release is out. It is off, with no address, until you set it.

## Going back to an older version

Database migrations are forward-only. To go back after an upgrade:

1. Stop the container.
2. Start the **old** image.
3. Restore the **Before update** backup that the new version took (System · Backups). An old version refuses a backup whose schema is newer than it knows, so use that one, not a later backup.

## Moving from the *arr apps

See the release notes: Setup step 4 (or `/import`) reads Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr **read-only**, shows a dry run, then imports. Keep the old apps running until you're happy; StayArrwhile never writes to them or touches their files.
