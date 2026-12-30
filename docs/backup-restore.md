# Backup and restore

## What a backup is

One file, `invoice-studio-20261226T020000Z.tar` (the time is UTC), made of:

| Entry           | Contents                                                                                                  |
| --------------- | --------------------------------------------------------------------------------------------------------- |
| `manifest.json` | App version, database migration version, PostgreSQL version, time, file count, and a checksum of the dump |
| `database.dump` | `pg_dump --format=custom` of the whole database                                                           |
| `files/…`       | Everything in `$DATA_DIR/files`: logos and generated PDFs                                                 |

**Treat a backup like a password.** It holds all your business data, your password
hash and your session records. Do not email it or put it somewhere shared.

Not included: your environment settings (`deploy/.env`, compose file, AI key). Keep
those somewhere safe yourself.

The database is dumped first and the files are read right after, without pausing the
app. A file saved during that moment can be missing from the backup; the database
rows are always consistent with each other.

## Scheduled backups

The server makes a backup on a schedule and keeps the newest ones:

| Setting            | Default              | Meaning                                                                                     |
| ------------------ | -------------------- | ------------------------------------------------------------------------------------------- |
| `BACKUP_SCHEDULE`  | `daily`              | `off`, `hourly`, `daily` (02:00 UTC), `weekly` (Sunday 02:00 UTC), or a duration like `12h` |
| `BACKUP_RETENTION` | `14`                 | Successful backups kept. Older archives are deleted. `0` keeps all                          |
| `BACKUP_DIR`       | `/backups` in Docker | Where archives go                                                                           |

Only one backup runs at a time. A failed backup is not retried; the next scheduled
run tries again, and the failure is listed with its reason. The schedule runs inside
the server. A run missed while the server was stopped is made up with one backup at the
next start, which also happens when there is no successful backup yet.

## Settings → Backups

Open **Settings → Backups** to see every run (scheduled, "Back up now" and
command-line) with its outcome, size and file count, to start a backup with
**Back up now**, and to **Download** an archive.

Downloads need your signed-in session, are never cached by browsers or proxies, and
are recorded in the audit log. A run marked "File deleted" means the archive is no
longer in the backup directory.

Restoring is not available in the app, on purpose: it replaces everything, it must
run while the app is stopped, and a stolen session should never be able to wipe the
database. Restore is a command you run on the server.

## From the command line

```sh
docker compose exec app invoice-studio backup
# /backups/invoice-studio-20261226T101500Z.tar (1893421 bytes)
```

## Keep copies somewhere else

A backup on the same disk as the database does not protect you from losing the disk.
Copy archives off the machine regularly.

Copy one out of the Docker volume:

```sh
docker compose cp app:/backups/invoice-studio-20261226T101500Z.tar .
```

Or store backups in a host folder, which you can then sync with `rclone`, `restic`,
a NAS or any other tool. In your compose file replace the `app-backups` volume on the
app service:

```yaml
volumes:
  - app-data:/data
  - /srv/invoice-studio/backups:/backups
```

and make the folder writable by the app's user (uid 100):

```sh
sudo mkdir -p /srv/invoice-studio/backups && sudo chown 100:101 /srv/invoice-studio/backups
```

## Restore

You need a backup file, the same or a newer Invoice Studio version than the one that
made it (see "Versions" below), and the app stopped.

### Onto a fresh install

1. Prepare the install ([setup](setup.md)) but start **only the database**, so the app
   does not create tables first. The restore command needs an empty database and an
   empty files folder:

   ```sh
   docker compose -f deploy/docker-compose.vps.yml up -d db
   ```

   (If you already started the app, stop it and use `--force` as described below.)

2. Put the archive where the app container can read it, e.g. the backups volume:

   ```sh
   docker compose -f deploy/docker-compose.vps.yml run --rm --no-deps \
     -v "$PWD:/restore:ro" app restore /restore/invoice-studio-20261226T101500Z.tar
   ```

   If the archive is already in the `/backups` volume, use
   `app restore /backups/<file>`.

3. Start the app: `docker compose -f deploy/docker-compose.vps.yml up -d`.

   Sign in with the account from the backup. Your sessions from before the backup
   are valid again, and sessions created since are gone.

### Replacing an install that has data

Use `--force`. It **deletes** the current database contents and files first, so be
sure you have the right archive (and take a fresh `backup` first if in doubt):

```sh
docker compose -f deploy/docker-compose.vps.yml stop app
docker compose -f deploy/docker-compose.vps.yml run --rm --no-deps app restore --force /backups/<file>
docker compose -f deploy/docker-compose.vps.yml up -d
```

Without `--force` the command refuses and changes nothing when the database already
has tables or the files folder is not empty:

```
error: the database or the files directory already contains data: the database already has 26 tables. Restore into an empty database, or add --force to replace everything
```

### What restore checks

- The file is an Invoice Studio backup in a format this version reads.
- The dump's checksum matches the manifest (a damaged or cut-off file is refused).
- The backup's migration version is not newer than the app's. If it is, upgrade the
  app first.
- Nothing is written to the database until all of that passes.

After loading the data, restore applies any newer migrations, so a backup from an
older version is brought up to date. Then it marks backup rows whose archives are
not in `BACKUP_DIR` as "File deleted" and rows that were running at backup time as
failed.

### Versions

| Backup made by | Restored by   | Result                                         |
| -------------- | ------------- | ---------------------------------------------- |
| older version  | newer version | Works; the database is upgraded after loading. |
| same version   | same version  | Works.                                         |
| newer version  | older version | Refused. Upgrade the app, then restore.        |

PostgreSQL major versions follow the same rule: restore into PostgreSQL 19 or newer.

## Test your backups

A backup you have never restored is a hope, not a backup. Once, and after every
upgrade, restore the latest one into a scratch database:

```sh
docker compose -f deploy/docker-compose.vps.yml exec db psql -U invoice -d postgres -c 'CREATE DATABASE restore_test'
docker compose -f deploy/docker-compose.vps.yml run --rm --no-deps \
  -e DATABASE_URL='postgres://invoice:<password>@db:5432/restore_test?sslmode=disable' \
  -e DATA_DIR=/tmp/restore-test app restore /backups/<file>
docker compose -f deploy/docker-compose.vps.yml exec db psql -U invoice -d restore_test -c 'SELECT count(*) FROM invoices'
docker compose -f deploy/docker-compose.vps.yml exec db psql -U invoice -d postgres -c 'DROP DATABASE restore_test'
```

The project's CI runs this round trip on every change (`scripts/smoke-backup-restore.sh`).

## Without Docker

`invoice-studio backup` and `restore` need `pg_dump` and `pg_restore` from PostgreSQL
19 on the `PATH` (or set `PG_DUMP_BIN` and `PG_RESTORE_BIN`). They read the same
environment variables as `serve`.
