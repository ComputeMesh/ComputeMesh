#!/bin/sh
# Tests the guest built by guest/build.sh, on any x86 computer with Docker.
# Memory encryption and the signed report need an AMD EPYC server.
set -eu
cd "$(dirname "$0")/.."
docker build -q --platform linux/amd64 -t mesh-guest-test -f guest/test.Dockerfile guest >/dev/null
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o bin/guest/runtime.test ./internal/runtime
inside() { docker run --rm --platform linux/amd64 -v "$PWD/bin/guest:/guest:ro" -v "$PWD/guest:/src:ro" -v "$PWD/internal/confidential/evidence.go:/evidence.go:ro" mesh-guest-test "$@"; }
inside bash /src/hostile.sh
inside sh -c 'cp -r /guest /work && MESH_GUEST_DIR=/work /guest/runtime.test -test.run TestConfidentialGuest -test.v -test.timeout 25m'
