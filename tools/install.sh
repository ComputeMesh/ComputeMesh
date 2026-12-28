#!/bin/sh
# Builds the job-type image into the Mac VM image. Stop the agent first.
set -eu
cd "$(dirname "$0")"
limactl start --tty=false mesh-base
trap 'limactl stop mesh-base' EXIT
limactl shell --workdir / mesh-base mkdir -p /tmp/tools
for f in Dockerfile embed.py tools.py; do
  limactl shell --workdir / mesh-base sh -c "cat > /tmp/tools/$f" < "$f"
done
limactl shell --workdir / mesh-base sudo nerdctl build -t mesh.local/tools:v2 /tmp/tools
