#!/bin/sh
# Prepares a TEMPORARY Linux machine with an NVIDIA card for run.py: a server, a
# test storage and a real agent, all on this machine. It installs packages and
# trusts a test certificate, so use a machine that you delete afterwards.
# Needs Ubuntu or Debian, the NVIDIA driver, Docker with Compose, and sudo.
set -eu
cd "$(dirname "$0")/../.."
[ "${1:-}" = -yes ] || { echo "This changes the machine. Run it with -yes on a machine made for this test." >&2; exit 1; }
nvidia-smi -L
export GPU_TEST_DIR="$HOME/gpu-test" GPU_TEST_HOST
GPU_TEST_HOST=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')
mkdir -p "$GPU_TEST_DIR/bucket"
chmod 700 "$GPU_TEST_DIR/bucket"
sudo apt-get update -q
sudo apt-get install -yq zstd ffmpeg espeak-ng python3-venv openssl

cd "$GPU_TEST_DIR"
if [ ! -f ca.pem ]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj "/CN=ComputeMesh GPU test" -keyout ca.key -out ca.pem 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj "/CN=$GPU_TEST_HOST" -keyout tls.key -out tls.csr 2>/dev/null
  printf 'subjectAltName=IP:%s\n' "$GPU_TEST_HOST" >san
  openssl x509 -req -in tls.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 7 -extfile san -out tls.pem 2>/dev/null
  sudo cp ca.pem /usr/local/share/ca-certificates/computemesh-gpu-test.crt
  sudo update-ca-certificates >/dev/null
fi
cd - >/dev/null
sudo systemctl stop gpu-test-storage 2>/dev/null || true
sudo systemd-run --collect --unit gpu-test-storage --uid "$(id -u)" python3 "$PWD/test/gpu/storage.py" "$GPU_TEST_DIR/bucket" "$GPU_TEST_DIR/tls.pem" "$GPU_TEST_DIR/tls.key" "$GPU_TEST_HOST" 9443

docker compose -f compose.yaml -f test/gpu/compose.yaml up -d --build --wait
key=$(docker compose -f compose.yaml -f test/gpu/compose.yaml exec -T api cat /home/mesh/.computemesh/api.key)
(umask 077; printf '%s' "$key" >"$GPU_TEST_DIR/key")
printf 'https://%s:9443' "$GPU_TEST_HOST" >"$GPU_TEST_DIR/endpoint"

# The same installer as for a provider. It offers all but 2 GB of the memory.
if [ ! -f "$HOME/.computemesh/agent.json" ]; then
  server=http://127.0.0.1:8080
  token=$(curl -fsS -X POST -H "Authorization: Bearer $key" $server/v1/enroll-tokens | sed 's/.*"token":"\([^"]*\)".*/\1/')
  mem=$(($(free -m | awk '/^Mem:/{print $2}') - 2000))
  curl -fsSL $server/install.sh | sh -s -- $server "$token" -yes -mem "$mem" -cpu "$(nproc)" -job-types ${RUNTIME:+-runtime "$RUNTIME"}
  sudo mkdir -p /etc/systemd/system/mesh-agent.service.d
  printf '[Service]\nEnvironment="MESH_STORAGE_ALLOW_HOSTS=%s"\n' "$GPU_TEST_HOST" | sudo tee /etc/systemd/system/mesh-agent.service.d/test.conf >/dev/null
  sudo systemctl daemon-reload
  sudo systemctl restart mesh-agent
fi
echo "Ready. Now: python3 test/gpu/run.py"
