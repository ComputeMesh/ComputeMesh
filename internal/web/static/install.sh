#!/bin/sh
# Adds this machine to ComputeMesh. Usage: install.sh SERVER TOKEN [-yes] [agent options]
# -yes installs what is missing without asking.
# -foreground runs in this window instead of as a background service.
# "install.sh SERVER -gvisor-only" only installs gVisor, for a Docker host.
set -eu
server=$1
token=$2
shift 2

yes=
foreground=
runtime=
context=
previous=
count=$#
while [ "$count" -gt 0 ]; do
  arg=$1
  shift
  count=$((count - 1))
  [ "$previous" = -runtime ] && runtime=$arg
  [ "$previous" = -context ] && context=$arg
  previous=$arg
  case $arg in
    -yes) yes=1 ;;
    -foreground) foreground=1 ;;
    *) set -- "$@" "$arg" ;;
  esac
done

os=$(uname -s)
case $(uname -m) in
  x86_64 | amd64) arch=amd64 limaarch=x86_64 ;;
  arm64 | aarch64) arch=arm64 limaarch=aarch64 ;;
  *) echo "This processor is not supported: $(uname -m)" >&2; exit 1 ;;
esac
[ "$os" = Darwin ] && [ "$arch" = arm64 ] && limaarch=arm64
dir="$HOME/.computemesh"
mkdir -p "$dir/bin"
PATH="$PATH:$dir/lima/bin"
export PATH

confirm() {
  [ -n "$yes" ] && return 0
  # The script itself arrives on standard input, so ask on the terminal.
  if ! (: </dev/tty) 2>/dev/null; then
    echo "No terminal to ask on. Add -yes to the command to allow it." >&2
    return 1
  fi
  printf '%s [y/N] ' "$1" >/dev/tty
  read -r answer </dev/tty
  [ "$answer" = y ] || [ "$answer" = Y ]
}

install_lima() {
  case $os-$limaarch in
    Darwin-x86_64) sum=ee8fdd7001c04ae27056b212cef451a5453fa9533858a2d74773dc8a179f9f6f ;;
    Darwin-arm64) sum=40fcf4757d218735382c25ac69b82eb6cff87e85f55eb476352372080d92cf51 ;;
    Linux-x86_64) sum=3abeb717581deae347d8ef0ae3e27483ece12b21416000774f6865008dafe399 ;;
    Linux-aarch64) sum=18cd5294b3433342c7063e953c3480f1cfbad1d623da190e4a6efacf8e8acac0 ;;
    *) echo "Lima is not available for $os $limaarch" >&2; return 1 ;;
  esac
  file="lima-2.3.2-$os-$limaarch.tar.gz"
  echo "Downloading Lima 2.3.2..."
  curl -fsSL "https://github.com/lima-vm/lima/releases/download/v2.3.2/$file" -o "$dir/$file"
  if command -v sha256sum >/dev/null; then got=$(sha256sum "$dir/$file"); else got=$(shasum -a 256 "$dir/$file"); fi
  if [ "${got%% *}" != "$sum" ]; then
    echo "The Lima download does not match its checksum; nothing was installed." >&2
    rm -f "$dir/$file"
    return 1
  fi
  mkdir -p "$dir/lima"
  tar -xzf "$dir/$file" -C "$dir/lima"
  rm -f "$dir/$file"
}

# Sets up what is needed to run each job in its own VM, after asking.
prepare_vm() {
  if ! command -v limactl >/dev/null; then
    echo "To run each job in its own VM, this installs Lima 2.3.2 into $dir/lima (no administrator rights)."
    confirm "Install it?" || return 1
    install_lima || return 1
  fi
  [ "$os" = Linux ] || return 0
  if ! command -v "qemu-system-$limaarch" >/dev/null; then
    if command -v apt-get >/dev/null; then
      qemu=qemu-system-x86
      [ "$arch" = arm64 ] && qemu=qemu-system-arm
      install="sudo apt-get install -y $qemu qemu-utils"
    elif command -v dnf >/dev/null; then
      install="sudo dnf install -y qemu-system-$limaarch qemu-img"
    else
      echo "Install QEMU (qemu-system-$limaarch) with your package manager, then run this again." >&2
      return 1
    fi
    echo "The VM also needs QEMU. This runs: $install"
    confirm "Run it?" || return 1
    $install </dev/tty || return 1
  fi
  if [ ! -w /dev/kvm ]; then
    echo "Your user may not use /dev/kvm yet. This runs: sudo usermod -aG kvm $(id -un)"
    confirm "Run it?" || return 1
    sudo usermod -aG kvm "$(id -un)" </dev/tty || return 1
    echo "Log out, log in again, then run the same command once more."
    exit 0
  fi
}

# Without a VM, gVisor still keeps other people's jobs away from the host kernel.
prepare_gvisor() {
  [ "$os" = Linux ] || return 1
  command -v docker >/dev/null || { echo "Docker is not installed. Install it, then run this again." >&2; return 1; }
  docker info >/dev/null 2>&1 || { echo "Your user cannot reach Docker. Start it, or add yourself to the docker group." >&2; return 1; }
  if docker info -f '{{json .Runtimes}}' | grep -q '"runsc"'; then
    if command -v nvidia-smi >/dev/null && ! grep -q nvproxy /etc/docker/daemon.json 2>/dev/null; then
      echo "To offer the GPU, gVisor needs GPU support. Run: sudo runsc install -- --nvproxy=true --nvproxy-allowed-driver-capabilities=compute,utility,video && sudo systemctl reload docker"
    fi
    return 0
  fi
  # The release is published in two formats; take the one this machine can unpack.
  if command -v zstd >/dev/null; then pack=zstd; elif command -v bzip2 >/dev/null; then pack=bz2
  else echo "Install zstd or bzip2, then run this again." >&2; return 1; fi
  case $arch-$pack in
    amd64-zstd) gvarch=x86_64 sum=d0c91b4fc45192c864f18097fbe455f475c7841c361fa1509686769693525e5eb4f3d30e1ddebc2fa3bd49aca3b9ef954c2459c108c12a290df95ba237db116f ;;
    arm64-zstd) gvarch=aarch64 sum=1712f1847819f1d8c921110570d8b444f6e1e87f50637d16156eb925220f31929b14e5fd7664878c493e9a8d351e65b7d3708052d343d14ab1c05f5c5d987fea ;;
    amd64-bz2) gvarch=x86_64 sum=65c0f20ad32e048f78b9cd93f9802a2fb6d6ba22cc1e2cd9036efd5b091c2605775bcb8d666ec7157335969bd829e7e4b8509f51ab0cb53ef2265becf8f92f2c ;;
    arm64-bz2) gvarch=aarch64 sum=f8c2cb8dfd305162577ea301d88d0b3d8f393eb19ea9e6f849b4bf6a43fd9c101e2ea6e47f5cbb857c9f6550c905fe5c11d815cd14ce7ce88a59327e2e8ea9a6 ;;
  esac
  echo "To let others use this machine without a VM, this installs gVisor into /usr/local/bin,"
  echo "adds it to Docker and reloads Docker. It needs sudo."
  confirm "Install it?" || return 1
  echo "Downloading gVisor..."
  file="$dir/gvisor.tar.$pack"
  curl -fsSL "https://storage.googleapis.com/gvisor/releases/release/20261221/$gvarch/gvisor.tar.$pack" -o "$file" || return 1
  got=$(sha512sum "$file")
  if [ "${got%% *}" != "$sum" ]; then
    echo "The gVisor download does not match its checksum; nothing was installed." >&2
    rm -f "$file"
    return 1
  fi
  flag=-j
  [ "$pack" = zstd ] && flag=--zstd
  sudo tar $flag -xf "$file" -C /usr/local/bin || return 1
  rm -f "$file"
  if command -v nvidia-smi >/dev/null; then
    sudo /usr/local/bin/runsc install -- --nvproxy=true --nvproxy-allowed-driver-capabilities=compute,utility,video || return 1
  else
    sudo /usr/local/bin/runsc install || return 1
  fi
  sudo systemctl reload docker || return 1
}

# Downloads Firecracker and a guest kernel, checked against known checksums.
prepare_firecracker() {
  [ "$os" = Linux ] || { echo "Firecracker runs on Linux only." >&2; return 1; }
  [ -e /dev/kvm ] || { echo "This machine has no /dev/kvm." >&2; return 1; }
  command -v docker >/dev/null && docker info >/dev/null 2>&1 || { echo "Install Docker and make sure your user can reach it." >&2; return 1; }
  command -v mkfs.ext4 >/dev/null || { echo "Install e2fsprogs (mkfs.ext4), then run this again." >&2; return 1; }
  if [ ! -w /dev/kvm ]; then
    echo "Your user may not use /dev/kvm yet. This runs: sudo usermod -aG kvm $(id -un)"
    confirm "Run it?" || return 1
    sudo usermod -aG kvm "$(id -un)" || return 1
    echo "Log out, log in again, then run the same command once more."
    exit 0
  fi
  case $arch in
    amd64) fcarch=x86_64 sum=400ed33374acad0ab938d0462bfcc4b86a972ea0ae36c8caaab2cf9dc9df5d4a ksum=e20e46d0c36c55c0d1014eb20576171b3f3d922260d9f792017aeff53af3d4f2 ;;
    arm64) fcarch=aarch64 sum=73ff6d342a3a318c8c233325dbcbc422ee40713ea174d53c190bf76cd2f6d19d ksum=e3544b10603acbf3db492cb52e000d22ba202cb4b63b9add027565683e11c591 ;;
  esac
  echo "This downloads Firecracker v1.19.0 and a guest kernel into $dir/fc."
  confirm "Download them?" || return 1
  mkdir -p "$dir/fc"
  fetch() {
    curl -fsSL "$1" -o "$2.new" || return 1
    got=$(sha256sum "$2.new")
    [ "${got%% *}" = "$3" ] || { echo "A download does not match its checksum; nothing was installed." >&2; rm -f "$2.new"; return 1; }
    mv "$2.new" "$2"
  }
  fetch "https://github.com/firecracker-microvm/firecracker/releases/download/v1.19.0/firecracker-v1.19.0-$fcarch.tgz" "$dir/fc/release.tgz" "$sum" || return 1
  tar -xzf "$dir/fc/release.tgz" -C "$dir/fc" || return 1
  mv "$dir/fc/release-v1.19.0-$fcarch/firecracker-v1.19.0-$fcarch" "$dir/fc/firecracker" || return 1
  rm -rf "$dir/fc/release.tgz" "$dir/fc/release-v1.19.0-$fcarch"
  fetch "https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/v1.15/$fcarch/vmlinux-6.1.155" "$dir/fc/vmlinux" "$ksum"
}

if [ "$token" = -gvisor-only ]; then
  prepare_gvisor || { echo "gVisor was not installed." >&2; exit 1; }
  echo "gVisor is ready. Now run the command from Add your hardware."
  exit 0
fi

# Pick the strongest isolation: a VM, then gVisor, then Docker for your own jobs.
# Docker and Kubernetes can also be chosen on purpose with -runtime.
if [ -z "$runtime" ] || [ "$runtime" = vm ]; then
  vm=
  if [ "$(id -u)" = 0 ] && [ "$runtime" = vm ]; then
    echo "The VM tool does not run as root. Run this as an ordinary user with sudo rights." >&2
    exit 1
  elif [ "$(id -u)" = 0 ]; then
    echo "Running as root, so jobs cannot get their own VM. For that, run this as an ordinary user with sudo rights."
  elif [ "$os" = Darwin ] || [ -e /dev/kvm ]; then
    if prepare_vm; then
      vm=1
    elif [ "$os" = Darwin ] || [ "$runtime" = vm ]; then
      echo "Nothing was added." >&2
      exit 1
    fi
  elif [ "$runtime" = vm ]; then
    echo "This machine has no /dev/kvm, so it cannot run jobs in a VM." >&2
    exit 1
  fi
  if [ -z "$vm" ]; then
    if prepare_gvisor; then
      set -- "$@" -runtime gvisor
    else
      echo "Continuing without a VM or gVisor: this machine will run only your own jobs, using Docker."
      set -- "$@" -runtime docker
    fi
  fi
elif [ "$runtime" = firecracker ]; then
  prepare_firecracker || { echo "Nothing was added." >&2; exit 1; }
elif [ "$runtime" = gvisor ]; then
  prepare_gvisor || { echo "Nothing was added." >&2; exit 1; }
fi

echo "Downloading the ComputeMesh agent..."
lower=$(echo "$os" | tr '[:upper:]' '[:lower:]')
curl -fsSL "$server/downloads/agent-$lower-$arch" -o "$dir/bin/mesh-agent.new"
chmod +x "$dir/bin/mesh-agent.new"
mv "$dir/bin/mesh-agent.new" "$dir/bin/mesh-agent"
agent="$dir/bin/mesh-agent"
# A cluster is a machine of its own, so it gets a service of its own.
name=mesh-agent
[ "$runtime" = k8s ] && name="mesh-agent-k8s-$(printf %s "$context" | tr -c 'A-Za-z0-9_-' '-')"

# systemd restarts the agent after a crash and starts it when the machine boots.
install_systemd() {
  command -v systemctl >/dev/null && [ -d /run/systemd/system ] && command -v sudo >/dev/null || return 1
  echo "To stay online, the agent runs as a system service ($name) under your user. It needs sudo."
  confirm "Install the service?" || return 1
  args=
  for a in "$@"; do args="$args \"$(printf %s "$a" | sed 's/[\\"]/\\&/g; s/%/%%/g; s/\$/$$/g')\""; done
  unit="${dir:?}/${name:?}.service"
  cat >"$unit" <<UNIT
[Unit]
Description=ComputeMesh agent
Wants=network-online.target
After=network-online.target docker.service
StartLimitIntervalSec=0

[Service]
User=$(id -un)
Environment="PATH=$PATH"
ExecStart="$agent"$args
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
UNIT
  sudo install -m 644 "$unit" "/etc/systemd/system/$name.service" </dev/null || return 1
  sudo systemctl daemon-reload </dev/null && sudo systemctl enable "$name" </dev/null && sudo systemctl restart "$name" </dev/null || return 1
  echo "Running in the background. You can close this window."
  echo "  Status: systemctl status $name"
  echo "  Logs:   journalctl -u $name -f"
  echo "  Stop:   sudo systemctl disable --now $name"
}

xml() { printf %s "$1" | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'; }

# launchd does the same on a Mac, while you are logged in.
install_launchd() {
  label="io.computemesh.$name"
  plist="$HOME/Library/LaunchAgents/$label.plist"
  echo "To stay online, the agent starts when you log in and restarts if it stops."
  confirm "Install it?" || return 1
  mkdir -p "$HOME/Library/LaunchAgents"
  {
    echo '<?xml version="1.0" encoding="UTF-8"?>'
    echo '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">'
    echo '<plist version="1.0"><dict>'
    echo "<key>Label</key><string>$label</string>"
    echo "<key>ProgramArguments</key><array><string>$(xml "$agent")</string>"
    for a in "$@"; do echo "<string>$(xml "$a")</string>"; done
    echo '</array>'
    echo "<key>EnvironmentVariables</key><dict><key>PATH</key><string>$(xml "$PATH")</string></dict>"
    echo '<key>RunAtLoad</key><true/>'
    echo '<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>'
    echo "<key>StandardOutPath</key><string>$(xml "$dir/$name.log")</string>"
    echo "<key>StandardErrorPath</key><string>$(xml "$dir/$name.log")</string>"
    echo '</dict></plist>'
  } >"$plist"
  launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
  launchctl bootstrap "gui/$(id -u)" "$plist" || return 1
  echo "Running in the background. You can close this window."
  echo "  Logs: tail -f $dir/$name.log"
  echo "  Stop: launchctl bootout gui/$(id -u)/$label, then delete $plist"
}

"$agent" -server "$server" -enroll "$token" -connect-only "$@"
if [ -z "$foreground" ]; then
  if [ "$os" = Darwin ]; then
    install_launchd -server "$server" "$@" && exit 0
  else
    install_systemd -server "$server" "$@" && exit 0
  fi
fi
echo "Starting. Keep this window open; press Ctrl+C to stop sharing."
exec "$agent" -server "$server" "$@"
