#!/bin/sh
# Backs up to object storage and removes the local copy. Run it every night.
# Usage: ./nightly.sh s3://BUCKET/backups
# A backup holds passwords and keys, so every file is encrypted before it leaves
# this server, for the certificate backup.crt beside this script. Make it with
# ./backup-key.sh on your own computer: this server cannot open its own backups.
# The bucket must still be private.
# It needs the "aws" command (or a compatible one) with permission to write only.
set -eu
to=${1:?usage: ./nightly.sh s3://BUCKET/backups}
here=$(cd "$(dirname "$0")" && pwd)
[ -s "$here/backup.crt" ] || { echo "no backup.crt: run ./backup-key.sh on your own computer and copy backup.crt here" >&2; exit 1; }
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
"$here/backup.sh" "$work" >/dev/null
# An empty file would mean the backup did not happen.
for f in "$work"/*; do
  [ -s "$f" ] || { echo "empty backup file: $f" >&2; exit 1; }
done
for f in "$work"/*; do
  openssl cms -encrypt -binary -aes-256-gcm -outform DER -in "$f" -out "$f.enc" \
    -recip "$here/backup.crt" -keyopt rsa_padding_mode:oaep -keyopt rsa_oaep_md:sha256
  rm "$f"
done
day=$(date +%Y-%m-%d)
aws s3 cp "$work" "$to/$day/" --recursive --only-show-errors
echo "backup $day: $(ls "$work" | wc -l | tr -d ' ') files uploaded"
