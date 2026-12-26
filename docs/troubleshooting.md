# Troubleshooting

Start with the logs and the health check:

```sh
docker compose -f deploy/docker-compose.vps.yml logs --tail=100 app
curl -s http://127.0.0.1:8080/api/v1/health
```

## The app exits at start

| Message                                   | Fix                                                                                                                                                                                                                     |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL is required`                | Set `DATABASE_URL` (the compose files do this for you).                                                                                                                                                                 |
| `connect to database: …`                  | The database is down or the URL or password is wrong. Check `docker compose ps`. The password only applies when the database is first created: changing `POSTGRES_PASSWORD` later needs `ALTER USER` or a fresh volume. |
| `TRUSTED_PROXIES: …`                      | Use IP addresses or CIDR ranges separated by commas, e.g. `127.0.0.1,172.29.7.0/24`.                                                                                                                                    |
| `BACKUP_SCHEDULE "…": use off, hourly, …` | Use `off`, `hourly`, `daily`, `weekly` or a duration such as `12h`.                                                                                                                                                     |
| `renderer: …`                             | `TYPST_BIN` or `FONT_DIR` is wrong. The Docker image sets both.                                                                                                                                                         |
| `job queue migrations: …`                 | The database user cannot create tables, or two versions are migrating at once. Run `invoice-studio migrate` once.                                                                                                       |

## Health says `degraded`

The database did not answer a ping, or the PDF renderer is missing. Check `docker compose ps` for the
database and the app log for `renderer ready`.

## Sign-in fails behind a proxy

- **"request must come from this site"**: the proxy is not sending the public host.
  Send `X-Forwarded-Host $http_host` (nginx) or set `httpHostHeader` (Cloudflare Tunnel).
- **Sign-in works but you are signed out on the next page**: the session cookie is
  `Secure` and you are using plain HTTP. Use HTTPS, or for a trusted local network set
  `SECURE_COOKIES=false`.
- **Everyone appears with the proxy's address, or sign-in lockouts hit everyone**:
  `TRUSTED_PROXIES` does not include the proxy's address. See [nginx](nginx.md).
- **Too many sign-in attempts**: wait a few minutes. Repeated failures from one address
  or for one email are rate limited.

## Logo upload fails with 413

The proxy's body limit is too small. Set `client_max_body_size 10m;` in nginx.

## Backups

| Symptom                                     | Fix                                                                                                                                         |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Run is "Failed": `pg_dump not found`        | The PostgreSQL client tools are missing. The Docker image has them; outside Docker install PostgreSQL 19 client tools or set `PG_DUMP_BIN`. |
| `pg_dump failed: … server version mismatch` | The client is older than the server. Use client tools of the same major version as PostgreSQL.                                              |
| `backup directory …: permission denied`     | `BACKUP_DIR` must be writable by the app user (uid 100 in the image). `chown 100:101` the host folder.                                      |
| "A backup is already in progress"           | Wait for it. If the server stopped mid-backup, restarting the app marks it failed.                                                          |
| No scheduled backups appear                 | Check `BACKUP_SCHEDULE` is not `off` and that the server was running at the scheduled time (02:00 UTC for `daily`).                         |
| `restore: … already contains data`          | Restore into an empty database, or add `--force` (deletes current data). See [backup and restore](backup-restore.md).                       |
| `restore: … newer version`                  | Upgrade Invoice Studio first, then restore.                                                                                                 |

## Upgrade problems

If the app fails after an upgrade, see "Migrations have no automatic undo" in
[upgrades](upgrades.md) to go back to your backup.

## Disk is filling up

Check the size of the backup volume and lower `BACKUP_RETENTION`, or move
`BACKUP_DIR` to a bigger disk. Docker logs are capped at 10 MB × 5 files by
`docker-compose.vps.yml`.

## Locked out

See [forgotten password](forgotten-password.md).
