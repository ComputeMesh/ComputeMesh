#!/bin/sh
# Brings a backup made by backup.sh back, on a new server or after a loss.
# Usage: ./restore.sh DIRECTORY [STAMP]   STAMP: 20270131-020000; the newest if left out
# Files from nightly.sh have to be opened first, see backup-key.sh. It works only
# where nothing is installed yet, so it can never overwrite a running server.
set -eu
from=$(cd "${1:?usage: ./restore.sh DIRECTORY [STAMP]}" && pwd)
stamp=${2:-$(ls "$from" | sed -n 's/^env-\([0-9]*-[0-9]*\)$/\1/p' | sort | tail -n 1)}
cd "$(dirname "$0")"
for f in "env-$stamp" "computemesh-$stamp.dump" "keycloak-$stamp.dump" "files-$stamp.tar.gz"; do
  [ -s "$from/$f" ] || { echo "missing or empty: $from/$f" >&2; exit 1; }
done
[ ! -e .env ] || { echo ".env exists: this server is already set up. Restore on a new one." >&2; exit 1; }
grep -q '^API_DB_PASSWORD=.' "$from/env-$stamp" || { echo "this backup is from before the database logins were split" >&2; exit 1; }
umask 077
# init.sh prepares the folders and the sign-in service's settings. Its new
# passwords give way to the saved ones, which the saved data belongs to.
./init.sh "$(sed -n 's/^DOMAIN=//p' "$from/env-$stamp")" >/dev/null
cp "$from/env-$stamp" .env
stop() { echo "$1" >&2; rm -f .env; exit 1; }
docker compose up -d --wait db || stop "the database did not start"
tables=$(docker compose exec -T db psql -U postgres -d computemesh -Atc "SELECT count(*) FROM pg_tables WHERE schemaname='public'")
[ "$tables" = 0 ] || stop "there is already a database here: nothing was changed"
for db in computemesh keycloak; do
  docker compose exec -T db pg_restore -U postgres --exit-on-error -d "$db" < "$from/$db-$stamp.dump"
done
docker compose build api
docker compose run --rm -T owner
docker compose run --rm -T --no-deps api tar -C / -xz < "$from/files-$stamp.tar.gz"
echo "Restored the backup of $stamp. Next: docker compose up -d"
