# Environment reference

Invoice Studio reads its settings from environment variables. Every variable has a
default except `DATABASE_URL`. In Docker Compose, set them under `environment:` in
the compose file (or in `deploy/.env` for the ones the compose file passes through).
The full list lives in `apps/api/internal/platform/config/config.go`.

## Core

| Variable           | Default                                        | What it does                                                                                                                                                   |
| ------------------ | ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`     | none, **required**                             | PostgreSQL connection URL, e.g. `postgres://invoice:secret@db:5432/invoice_studio?sslmode=disable`. Backups need the URL form.                                 |
| `APP_ENV`          | `development` (`production` in the image)      | `production` turns on Secure session cookies by default.                                                                                                       |
| `HTTP_ADDR`        | `127.0.0.1:8080` (`0.0.0.0:8080` in image)     | Address and port the server listens on.                                                                                                                        |
| `MIGRATE_ON_START` | `true`                                         | Apply database migrations (and the job queue's) when the server starts. With `false`, run `invoice-studio migrate` yourself before starting a new version.     |
| `SECURE_COOKIES`   | `true` when `APP_ENV=production`, else `false` | Marks the session cookie `Secure` (HTTPS only). Set `false` only for plain-HTTP access on a trusted network, such as `deploy/docker-compose.yml` on localhost. |
| `TRUSTED_PROXIES`  | empty (trust none)                             | Comma-separated IPs or CIDR ranges of reverse proxies whose `X-Forwarded-For` is believed, e.g. `127.0.0.1` or `172.29.7.0/24`. See [nginx](nginx.md).         |

## Logging

| Variable     | Default                  | What it does                      |
| ------------ | ------------------------ | --------------------------------- |
| `LOG_FORMAT` | `text` (`json` in image) | `text` or `json`.                 |
| `LOG_LEVEL`  | `info`                   | `debug`, `info`, `warn`, `error`. |

## Files and rendering

| Variable                 | Default                                                | What it does                                                                                    |
| ------------------------ | ------------------------------------------------------ | ----------------------------------------------------------------------------------------------- |
| `DATA_DIR`               | `./data` (`/data` in image)                            | Where uploaded and generated files live (`$DATA_DIR/files`) and render scratch space.           |
| `TYPST_BIN`              | `./.tools/bin/typst` (`/usr/local/bin/typst` in image) | The Typst renderer used for PDFs and previews.                                                  |
| `FONT_DIR`               | `./fonts` (`/app/fonts` in image)                      | Fonts available to documents.                                                                   |
| `RENDER_CONCURRENCY`     | `0`                                                    | Parallel renders. `0` means the number of CPUs.                                                 |
| `RENDER_TIMEOUT_SECONDS` | `15`                                                   | A render that takes longer is stopped.                                                          |
| `WEB_DIR`                | empty                                                  | Serve the web app from this folder instead of the copy built into the binary. Development only. |

Relative paths are made absolute from the working directory at start.

## Backups

See [backup and restore](backup-restore.md).

| Variable           | Default                                   | What it does                                                                                                     |
| ------------------ | ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `BACKUP_DIR`       | `$DATA_DIR/backups` (`/backups` in image) | Where backup archives are written.                                                                               |
| `BACKUP_SCHEDULE`  | `daily`                                   | `off`, `hourly`, `daily` (02:00 UTC), `weekly` (Sunday 02:00 UTC), or a duration of at least `1m` such as `12h`. |
| `BACKUP_RETENTION` | `14`                                      | How many successful backups to keep. Older ones are deleted. `0` keeps everything.                               |
| `PG_DUMP_BIN`      | `pg_dump`                                 | The `pg_dump` program. Must be from PostgreSQL 19 (the image includes it).                                       |
| `PG_RESTORE_BIN`   | `pg_restore`                              | The `pg_restore` program.                                                                                        |

An invalid `BACKUP_SCHEDULE` or a negative `BACKUP_RETENTION` stops the server at
start with a message saying what to change.

## Exchange rates

See [financial rules](financial-rules.md) for how rates are used.

| Variable               | Default        | What it does                                                                                                            |
| ---------------------- | -------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `FX_PROVIDER`          | `currency-api` | Where exchange rates come from: `currency-api` (free, no key), `exchangerate-api`, or `none` (you enter rates by hand). |
| `FX_PROVIDER_URL`      | empty          | Use a different address for the provider, such as a mirror.                                                             |
| `FX_STALE_AFTER_HOURS` | `24`           | How old the newest rate may be before it is refreshed when a conversion needs it.                                       |

## AI (optional)

AI is off unless `AI_PROVIDER` is set. Setup steps and examples are in
[AI providers](ai-providers.md).

| Variable        | Default | What it does                                                                                                  |
| --------------- | ------- | ------------------------------------------------------------------------------------------------------------- |
| `AI_PROVIDER`   | unset   | `anthropic` or `openai-compatible`. Unset means AI is off. (`mock` exists for automated tests only.)          |
| `AI_MODEL`      | empty   | The model identifier. Required for `openai-compatible`.                                                       |
| `AI_API_KEY`    | empty   | The provider's key. Required for `anthropic`. Kept in the environment, never in the database.                 |
| `AI_BASE_URL`   | empty   | `openai-compatible`: the provider's base URL (required). With a key it must be `https`, except for localhost. |
| `AI_MAX_TOKENS` | `16000` | The most a single answer may use.                                                                             |
| `AI_TIMEOUT`    | `120s`  | How long one request to the provider may take, as a duration such as `90s` or `3m`.                           |

## Docker Compose variables

These are read by the compose files, not by the app.

| Variable                                                                                                   | Used in                  | What it does                                                                                                                                      |
| ---------------------------------------------------------------------------------------------------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `POSTGRES_PASSWORD`                                                                                        | both compose files       | Database password. Required in `docker-compose.vps.yml`; defaults to `invoice` in `docker-compose.yml`. Set before the database is first created. |
| `APP_PORT`                                                                                                 | `docker-compose.vps.yml` | Host port bound on `127.0.0.1`. Default `8080`.                                                                                                   |
| `INVOICE_STUDIO_IMAGE`                                                                                     | `docker-compose.vps.yml` | Use a prebuilt image instead of building. Default `invoice-studio:latest`.                                                                        |
| `LOG_LEVEL`, `BACKUP_SCHEDULE`, `BACKUP_RETENTION`, `AI_PROVIDER`, `AI_MODEL`, `AI_API_KEY`, `AI_BASE_URL` | `docker-compose.vps.yml` | Passed through to the app. Other variables can be added under `environment:`.                                                                     |

## Commands

`invoice-studio <command>` (in Docker: `docker compose exec app invoice-studio <command>`):

| Command                    | What it does                                                               |
| -------------------------- | -------------------------------------------------------------------------- |
| `serve` (default)          | Start the server and background jobs.                                      |
| `migrate`                  | Apply pending database and job-queue migrations, then exit.                |
| `backup`                   | Write a backup archive to `BACKUP_DIR` and print its path.                 |
| `restore [--force] <file>` | Restore a backup. See [backup and restore](backup-restore.md).             |
| `reset-password`           | Set a new owner password. See [forgotten password](forgotten-password.md). |
| `openapi`                  | Print the API description (JSON).                                          |
| `version`                  | Print the version.                                                         |
