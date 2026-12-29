#!/bin/sh
# Tests confidential jobs on a real AMD EPYC server. Run it as root on a server
# that holds nothing else, with Docker and QEMU 9.1 or newer:
#   guest/hardware-test.sh
# It changes nothing outside bin/guest and a temporary folder. Internet access is
# needed for the build and for AMD's certificates.
set -eu
cd "$(dirname "$0")/.."
stop() { echo "NOT READY: $*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || stop "run this as root"
[ "$(uname -sm)" = "Linux x86_64" ] || stop "this is not an x86 Linux server"
echo "processor: $(sed -n 's/^model name[^:]*: //p' /proc/cpuinfo | head -1)"
echo "kernel:    $(uname -r)"
grep -qE '^(Y|1)$' /sys/module/kvm_amd/parameters/sev_snp 2>/dev/null \
  || stop "SEV-SNP is off. In the BIOS switch on SMEE, SEV-ES, SNP memory coverage and SEV-SNP; the kernel must be 6.11 or newer"
[ "$(cat /sys/devices/system/cpu/smt/active)" = 0 ] || stop "hyperthreading (SMT) is on; turn it off in the BIOS"
[ -c /dev/sev ] && [ -c /dev/kvm ] || stop "/dev/sev or /dev/kvm is missing"
command -v docker >/dev/null || stop "Docker is not installed"
command -v qemu-system-x86_64 >/dev/null || stop "QEMU is not installed"
qemu-system-x86_64 -object sev-snp-guest,help 2>&1 | grep -q kernel-hashes || stop "QEMU is older than 9.1"
echo "qemu:      $(qemu-system-x86_64 --version | head -1)"
[ "${1:-}" != -check ] || { echo "this server is ready for the test"; exit 0; }

echo "== building the guest and comparing it with the published one"
guest/build.sh
go=$(sed -n 's/^FROM \(golang@sha256:[0-9a-f]*\) AS init$/\1/p' guest/Dockerfile)
docker run --rm -e CGO_ENABLED=0 -v "$PWD:/src" -w /src "$go" \
  go test -buildvcs=false -c -o bin/guest/runtime.test ./internal/runtime
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp bin/guest/OVMF.fd bin/guest/vmlinuz bin/guest/initrd "$work"
echo "== running jobs and attacks"
MESH_GUEST_SNP=1 MESH_GUEST_DIR="$work" bin/guest/runtime.test -test.run TestConfidentialGuest -test.v -test.timeout 25m
echo "PASSED. The checks that need a person are still open."
