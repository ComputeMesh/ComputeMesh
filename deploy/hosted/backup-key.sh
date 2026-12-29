#!/bin/sh
# Makes the key pair for backups. Run it on your own computer, not the server.
# Keep backup.key and its password safe, with a second copy: without them no
# backup can be opened. Copy only backup.crt to the server, beside nightly.sh.
# To open a backup file (needs OpenSSL 3):
#   openssl cms -decrypt -binary -inform DER -inkey backup.key -in FILE.enc -out FILE
set -eu
[ ! -e backup.key ] || { echo "backup.key already exists here: keeping it" >&2; exit 1; }
umask 077
openssl req -x509 -newkey rsa:4096 -sha256 -days 36500 -subj "/CN=ComputeMesh backups" -keyout backup.key -out backup.crt
echo "Made backup.key (keep it secret) and backup.crt (copy it to the server)."
