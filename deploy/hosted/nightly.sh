#!/bin/sh
# Backs up to object storage and removes the local copy. Run it every night.
# Usage: ./nightly.sh s3://BUCKET/backups
# The bucket must be private and encrypted: a backup holds passwords and keys.
# It needs the "aws" command (or a compatible one) with permission to write only.
set -eu
to=${1:?usage: ./nightly.sh s3://BUCKET/backups}
here=$(cd "$(dirname "$0")" && pwd)
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
"$here/backup.sh" "$work" >/dev/null
# An empty file would mean the backup did not happen.
for f in "$work"/*; do
  [ -s "$f" ] || { echo "empty backup file: $f" >&2; exit 1; }
done
day=$(date +%Y-%m-%d)
aws s3 cp "$work" "$to/$day/" --recursive --only-show-errors
echo "backup $day: $(ls "$work" | wc -l | tr -d ' ') files uploaded"
