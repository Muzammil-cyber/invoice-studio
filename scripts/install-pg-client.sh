#!/bin/sh
# Installs the PostgreSQL 19 client tools (pg_dump, pg_restore) on Debian or
# Ubuntu from the official PostgreSQL apt repository. CI uses it for the backup
# tests; the Docker image gets them from Alpine's postgresql19-client instead.
set -eu
sudo install -d /usr/share/postgresql-common/pgdg
sudo curl -fsSL -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc https://www.postgresql.org/media/keys/ACCC4CF8.asc
. /etc/os-release
echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt ${VERSION_CODENAME}-pgdg main" |
  sudo tee /etc/apt/sources.list.d/pgdg.list >/dev/null
sudo apt-get update -qq
sudo apt-get install -y -qq postgresql-client-19
pg_dump --version
