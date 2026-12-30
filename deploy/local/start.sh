#!/bin/sh
# Makes the key you sign in with at the first start, then runs the server.
set -eu
umask 077
key=$HOME/.computemesh/api.key
[ -s "$key" ] || od -An -N24 -tx1 /dev/urandom | tr -d ' \n' > "$key"
MESH_API_KEY=$(cat "$key")
export MESH_API_KEY
exec api
