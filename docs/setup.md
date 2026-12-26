# Initial setup

Invoice Studio runs as two containers: the app and PostgreSQL. This guide gets a
copy running on your own machine or on a server.

## What you need

- Docker with Compose v2 (`docker compose version` works).
- About 1 GB of free disk and 512 MB of free memory to start.
- For a server: a domain name and a way to serve it over HTTPS. See
  [nginx](nginx.md) or [Cloudflare Tunnel](cloudflare-tunnel.md).

## On your own computer

```sh
git clone https://github.com/<you>/invoice-studio.git   # or download the source
cd invoice-studio
docker compose -f deploy/docker-compose.yml up --build -d
```

Open <http://127.0.0.1:8080>. The first visit shows the setup wizard: your name,
email and password, then your business name and default currency. That creates the
one owner account. There are no other users.

This file publishes the app on `127.0.0.1` only, so nothing outside your computer
can reach it. It uses the database password `invoice` unless you set
`POSTGRES_PASSWORD` (do that before you enter real data, and set it before the
first start: PostgreSQL only reads it when it creates the database).

## On a server

Use `deploy/docker-compose.vps.yml`. It does not publish PostgreSQL, publishes the
app on `127.0.0.1:8080` only (for a reverse proxy on the same machine), pins the
Docker network so `TRUSTED_PROXIES` stays correct, and refuses to start without a
database password.

```sh
cp deploy/.env.vps.example deploy/.env
# edit deploy/.env: set POSTGRES_PASSWORD to a long random value
#   openssl rand -hex 24
docker compose -f deploy/docker-compose.vps.yml up -d --build
```

Then put HTTPS in front of port 8080:

- [nginx on the same server](nginx.md), or
- [Cloudflare Tunnel](cloudflare-tunnel.md), which needs no open ports.

Do not open port 8080 to the internet. The app speaks plain HTTP and the session
cookie is only sent over HTTPS when `APP_ENV=production` (the Docker image sets
that).

Open your domain and complete the setup wizard. Setup can only run once; after the
owner exists the page is not reachable.

## Check that it works

```sh
docker compose -f deploy/docker-compose.vps.yml ps          # both services "healthy"
curl -s http://127.0.0.1:8080/api/v1/health                 # {"status":"ok",...}
```

`status` is `degraded` if the database or the PDF renderer is not working: see
[troubleshooting](troubleshooting.md).

## What is stored where

| Data                                  | Where                                                 |
| ------------------------------------- | ----------------------------------------------------- |
| Invoices, clients, payments, settings | PostgreSQL, volume `db-data`                          |
| Logos and generated PDFs              | `/data/files` in the app container, volume `app-data` |
| Backups                               | `/backups` in the app container, volume `app-backups` |

Backups are on by default (daily). Read [backup and restore](backup-restore.md) now,
before you need it, and copy backups off the server.

## Next steps

- [Environment reference](environment.md): every setting.
- [Backup and restore](backup-restore.md)
- [Upgrades](upgrades.md)
- [AI providers](ai-providers.md) (optional)
- [Forgotten password](forgotten-password.md)
