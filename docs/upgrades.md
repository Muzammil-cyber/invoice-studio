# Upgrades and migrations

## Upgrade

1. **Back up first**: Settings → Backups → Back up now, then download the file, or run
   `docker compose exec app invoice-studio backup`.
2. Get the new version and restart.

   Built from source:

   ```sh
   git pull
   docker compose -f deploy/docker-compose.vps.yml up -d --build
   ```

   Prebuilt image: set `INVOICE_STUDIO_IMAGE` to the new tag and run
   `docker compose -f deploy/docker-compose.vps.yml pull app && docker compose -f deploy/docker-compose.vps.yml up -d`.

3. Check `curl -s http://127.0.0.1:8080/api/v1/health`: `status` is `ok` and `version`
   is the new one.

Your data lives in volumes, so replacing the container keeps it. Read the release
notes before upgrading across several versions.

## Migrations

Database changes are applied automatically when the server starts
(`MIGRATE_ON_START=true`, the default). Two sets run, in this order:

1. The app's own migrations (embedded in the binary, tracked in `goose_db_version`).
2. The job queue's tables (`river_*`).

Each is applied once and in order. Starting a new version on an old database upgrades
it; starting an old version on a newer database is not supported.

To control when they run, set `MIGRATE_ON_START=false` and run them yourself before
starting the new version:

```sh
docker compose -f deploy/docker-compose.vps.yml run --rm --no-deps app migrate
```

Migrations have no automatic undo. If an upgrade goes wrong, go back:

1. Stop the app.
2. Start the **previous** version's image.
3. [Restore](backup-restore.md) the backup you took in step 1 with `--force`.

## Things that stay the same

- Invoice numbers, issued invoice snapshots and payments are never rewritten by an
  upgrade.
- The session cookie keeps working across upgrades (sessions live in the database).

## PostgreSQL upgrades

The compose files use `postgres:19-alpine`. Going to a later major version means
dumping and restoring the data: take a backup, start a new empty PostgreSQL with the
new image, and [restore](backup-restore.md) into it. The image's `postgresql19-client`
tools (used by backups) must match the server's major version: when you move the
database to a newer major, rebuild the app image with the matching client package
(`postgresql<N>-client` in `deploy/Dockerfile`).
