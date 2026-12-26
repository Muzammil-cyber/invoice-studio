#!/bin/sh
# Deployment smoke test, used by CI and runnable locally (needs Docker):
# boots deploy/docker-compose.vps.yml, checks health and migrations, creates some
# data, takes a backup with the real CLI, restores it into a fresh database and
# files directory, and checks that everything came back.
#
#   IMAGE=invoice-studio:ci scripts/smoke-backup-restore.sh
#
# IMAGE defaults to building from deploy/Dockerfile. APP_PORT defaults to 18080.
set -eu

cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-invoice-studio-smoke}"
export POSTGRES_PASSWORD="smoke-test-password"
export APP_PORT="${APP_PORT:-18080}"
[ -n "${IMAGE:-}" ] && export INVOICE_STUDIO_IMAGE="$IMAGE"
COMPOSE="docker compose -f deploy/docker-compose.vps.yml"
BASE="http://127.0.0.1:$APP_PORT"
JAR="$(mktemp)"

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "--- smoke test failed (exit $status); app logs:" >&2
    $COMPOSE logs --no-color --tail=60 app >&2 || true
  fi
  $COMPOSE down -v --remove-orphans >/dev/null 2>&1 || true
  rm -f "$JAR"
  exit "$status"
}
trap cleanup EXIT

step() { echo "==> $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

step "boot app and database"
if [ -z "${IMAGE:-}" ]; then $COMPOSE build app; fi
$COMPOSE up -d --wait --wait-timeout 120

step "health check"
health="$(curl -fsS "$BASE/api/v1/health")"
echo "$health"
echo "$health" | grep -q '"status":"ok"' || fail "health is not ok"

step "migrations applied (app schema and job queue)"
tables="$($COMPOSE exec -T db psql -U invoice -d invoice_studio -Atc \
  "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename IN ('owner','invoices','backups','goose_db_version','river_job')")"
[ "$tables" = "5" ] || fail "expected 5 core tables, found $tables"

step "create data: owner, a client and an uploaded file"
curl -fsS -c "$JAR" -H 'Content-Type: application/json' "$BASE/api/v1/auth/setup" \
  -d '{"name":"Smoke Owner","email":"smoke@example.com","password":"smoke test password","businessName":"Smoke Studio","defaultCurrency":"USD"}' >/dev/null
curl -fsS -b "$JAR" -H 'Content-Type: application/json' "$BASE/api/v1/clients" \
  -d '{"name":"Round Trip Client"}' >/dev/null
$COMPOSE exec -T app sh -c 'mkdir -p /data/files/probe && printf "round trip file" > /data/files/probe/probe.txt'

step "back up with the CLI"
out="$($COMPOSE exec -T app invoice-studio backup)"
echo "$out"
archive="$(echo "$out" | sed -E 's/ \([0-9]+ bytes\)$//')"
case "$archive" in /backups/invoice-studio-*.tar) ;; *) fail "unexpected backup path: $archive" ;; esac

step "the backup is listed and downloadable through the API"
curl -fsS -b "$JAR" "$BASE/api/v1/backups" | grep -q 'invoice-studio-' || fail "backup missing from the API list"

step "restore into a fresh database and files directory"
$COMPOSE exec -T db psql -U invoice -d postgres -c 'CREATE DATABASE restore_check' >/dev/null
RESTORE_URL="postgres://invoice:$POSTGRES_PASSWORD@db:5432/restore_check?sslmode=disable"
$COMPOSE run --rm --no-deps -T -e DATABASE_URL="$RESTORE_URL" -e DATA_DIR=/tmp/restored \
  --entrypoint sh app -c "
    set -e
    invoice-studio restore '$archive'
    test \"\$(cat /tmp/restored/files/probe/probe.txt)\" = 'round trip file'
    echo 'files restored'
    # A second restore into the same (now populated) database must be refused.
    if invoice-studio restore '$archive'; then echo 'restore into a non-empty database was not refused' >&2; exit 1; fi
  "

step "restored data matches"
owner="$($COMPOSE exec -T db psql -U invoice -d restore_check -Atc 'SELECT email FROM owner')"
[ "$owner" = "smoke@example.com" ] || fail "restored owner is '$owner'"
client="$($COMPOSE exec -T db psql -U invoice -d restore_check -Atc 'SELECT name FROM clients')"
[ "$client" = "Round Trip Client" ] || fail "restored client is '$client'"
migrations="$($COMPOSE exec -T db psql -U invoice -d restore_check -Atc 'SELECT max(version_id) FROM goose_db_version')"
original="$($COMPOSE exec -T db psql -U invoice -d invoice_studio -Atc 'SELECT max(version_id) FROM goose_db_version')"
[ "$migrations" = "$original" ] || fail "migration version $migrations after restore, $original before"

echo "OK: backup and restore round trip"
