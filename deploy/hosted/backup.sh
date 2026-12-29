#!/bin/sh
# Saves the databases, stored files and keys. Usage: ./backup.sh DIRECTORY
# The result holds secrets: keep it encrypted and away from this server.
set -eu
out=${1:?usage: ./backup.sh DIRECTORY}
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")"
umask 077
stamp=$(date +%Y%m%d-%H%M%S)
for db in computemesh keycloak; do
  docker compose exec -T db pg_dump -U postgres -Fc "$db" > "$out/$db-$stamp.dump"
done
docker compose exec -T api tar -C / -cz app/data home/mesh/.computemesh > "$out/files-$stamp.tar.gz"
cp .env "$out/env-$stamp"
echo "Saved to $out"
