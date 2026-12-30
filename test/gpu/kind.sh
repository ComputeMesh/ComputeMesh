#!/bin/sh
# Makes a small Kubernetes cluster with gVisor on the test machine and adds it the
# way a provider does, with the import file. Run setup.sh first, then:
#   sh test/gpu/kind.sh && python3 test/gpu/run.py kubernetes
set -eu
[ "$(uname -m)" = x86_64 ] || { echo "only for x86_64" >&2; exit 1; }
W="$HOME/gpu-test"
mkdir -p "$W/bin" "$W/gvisor"
cd "$W"
host=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')
sudo apt-get install -yq bzip2 >/dev/null
if [ ! -x bin/kind ]; then
  U=https://github.com/kubernetes-sigs/kind/releases/latest/download
  curl -fsSLo kind-linux-amd64 $U/kind-linux-amd64
  curl -fsSL $U/kind-linux-amd64.sha256sum | sha256sum -c -
  install kind-linux-amd64 bin/kind
  V=$(curl -fsSL https://dl.k8s.io/release/stable.txt)
  curl -fsSLo bin/kubectl "https://dl.k8s.io/release/$V/bin/linux/amd64/kubectl"
  echo "$(curl -fsSL "https://dl.k8s.io/release/$V/bin/linux/amd64/kubectl.sha256")  bin/kubectl" | sha256sum -c -
  chmod +x bin/kubectl
fi
if [ ! -f gvisor/runsc ]; then
  curl -fsSLo gvisor.tar.bz2 https://storage.googleapis.com/gvisor/releases/release/20261221/x86_64/gvisor.tar.bz2
  echo "65c0f20ad32e048f78b9cd93f9802a2fb6d6ba22cc1e2cd9036efd5b091c2605775bcb8d666ec7157335969bd829e7e4b8509f51ab0cb53ef2265becf8f92f2c  gvisor.tar.bz2" | sha512sum -c -
  tar -xjf gvisor.tar.bz2 -C gvisor
fi
cat >kind.yaml <<'Y'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
containerdConfigPatches:
  - |-
    [plugins."io.containerd.cri.v1.runtime".containerd.runtimes.runsc]
      runtime_type = "io.containerd.runsc.v1"
    [plugins."io.containerd.grpc.v1.cri".containerd.runtimes.runsc]
      runtime_type = "io.containerd.runsc.v1"
Y
bin/kind get clusters 2>/dev/null | grep -qx gpu-test || bin/kind create cluster --name gpu-test --config kind.yaml --wait 180s
k="bin/kubectl --context kind-gpu-test"
docker cp gvisor/. gpu-test-control-plane:/usr/local/bin/
docker exec gpu-test-control-plane systemctl restart containerd
echo '{"apiVersion":"node.k8s.io/v1","kind":"RuntimeClass","metadata":{"name":"gvisor"},"handler":"runsc"}' | $k apply -f -
token=$(curl -fsS -X POST -H "Authorization: Bearer $(cat key)" http://127.0.0.1:8080/v1/enroll-tokens | sed 's/.*"token":"\([^"]*\)".*/\1/')
$k apply -f "http://$host:8080/import/$token.yaml?cpu=2&mem=4000"
$k -n computemesh-agent rollout status deploy/agent --timeout=240s
for _ in $(seq 60); do $k -n computemesh-agent get secret computemesh-identity >/dev/null 2>&1 && break; sleep 3; done
# Its storage in this test has a private address and a test certificate.
$k -n computemesh-agent create configmap test-ca --from-file=/etc/ssl/certs/ca-certificates.crt
$k -n computemesh-agent patch deploy agent -p '{"spec":{"template":{"spec":{"volumes":[{"name":"ca","configMap":{"name":"test-ca"}}],"containers":[{"name":"agent","volumeMounts":[{"name":"ca","mountPath":"/ca"}],"env":[{"name":"SSL_CERT_FILE","value":"/ca/ca-certificates.crt"},{"name":"MESH_STORAGE_ALLOW_HOSTS","value":"'"$host"'"}]}]}}}}'
$k -n computemesh-agent rollout status deploy/agent --timeout=240s
$k -n computemesh-agent logs deploy/agent --tail=15
touch kind
