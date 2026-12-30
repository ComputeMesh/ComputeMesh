#!/bin/sh
# Runs jobs of two customers on four machines in one private network, with real
# agents, gVisor and Docker. The machines are containers on this computer that
# are deleted afterwards. Needs Docker, Go, bzip2 and about 1 GB of free memory.
set -eu
cd "$(dirname "$0")/../.."
dir=${MESH_TEST_DIR:-$(mktemp -d)}
mkdir -p "$dir"
arch=$(docker info -f '{{.Architecture}}')
goarch=amd64
[ "$arch" = aarch64 ] && goarch=arm64
[ -f "$dir/gvisor.tar.bz2" ] || curl -fsSLo "$dir/gvisor.tar.bz2" "https://storage.googleapis.com/gvisor/releases/release/20261221/$arch/gvisor.tar.bz2"
CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -o "$dir/agent" ./cmd/agent
images="$(grep -ho 'busybox:[^"]*' internal/runtime/runtime.go) $(grep -ho 'alpine:[^"]*' internal/runtime/runtime.go)"
servers="mesh-server-1 mesh-server-2 mesh-server-3 mesh-server-4"
clean() { docker rm -fv $servers >/dev/null 2>&1 || true; docker network rm mesh-servers >/dev/null 2>&1 || true; }
if [ -z "${MESH_TEST_KEEP:-}" ]; then # set it to use the same machines again
  trap clean EXIT
fi
if [ -n "${MESH_TEST_KEEP:-}" ] && [ "$(docker ps -q --filter name=mesh-server- | wc -l)" -eq 4 ]; then
  for s in $servers; do
    docker exec "$s" sh -c 'pkill -9 -x agent; sleep 1; docker ps -aq | xargs -r docker rm -f; rm -rf /root/mesh' >/dev/null || true
    docker cp -q "$dir/agent" "$s:/agent"
  done
else
clean
docker network create mesh-servers >/dev/null
for s in $servers; do
  # Privileged, because each of them runs its own Docker.
  docker create --privileged --network mesh-servers --name "$s" -v /var/lib/docker docker:dind sh -c \
    'mkdir -p /opt/gvisor && tar xjf /gvisor.tar.bz2 -C /opt/gvisor && ln -s /opt/gvisor/runsc /opt/gvisor/containerd-shim-runsc-v1 /usr/local/bin/ && exec dockerd-entrypoint.sh dockerd --add-runtime runsc=/opt/gvisor/runsc' >/dev/null
  docker cp -q "$dir/gvisor.tar.bz2" "$s:/gvisor.tar.bz2"
  docker cp -q "$dir/agent" "$s:/agent"
  docker start "$s" >/dev/null
done
for s in $servers; do
  (i=0; until docker exec "$s" docker info >/dev/null 2>&1; do i=$((i + 1)); [ $i -lt 60 ] || exit 1; sleep 1; done
  for image in $images; do docker exec "$s" docker pull -q "$image" >/dev/null; done) &
done
wait
fi
MESH_TEST_SERVERS="$servers" go test ./test -run TestTeam -count=1 -v
