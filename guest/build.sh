#!/bin/sh
# Builds the confidential guest into bin/guest. With -publish, its measurements
# become the ones customers accept; without, they are compared with those.
set -eu
cd "$(dirname "$0")/.."
docker build --platform linux/amd64 -f guest/Dockerfile --output bin/guest .
known=internal/confidential/measurements.json
if [ "${1:-}" = -publish ]; then
  { echo '{"guests": ['; cat bin/guest/release.json; echo ']}'; } > "$known"
  echo "published in $known"
elif python3 -I -c 'import json,sys; sys.exit(json.load(open(sys.argv[1])) not in json.load(open(sys.argv[2]))["guests"])' bin/guest/release.json "$known"; then
  echo "the same as published"
else
  echo "NOT the same as published" >&2
  exit 1
fi
