#!/bin/bash
# Plays the owner of a machine who tries to get into the guest. Runs inside the
# test image; /guest is the built guest and /src this folder.
set -u
mkdir -p /tmp/t && cd /tmp/t
line=$(sed -n 's/^\tCommandLine = "\(.*\)"$/\1/p' /evidence.go)
base="qemu-system-x86_64 -nodefaults -no-user-config -display none -serial stdio -no-reboot -m 512M -smp 1 -cpu max -machine q35"

# What the processor would measure: the checksums of the published files.
at=$(PYTHONPATH=/measure python3 - "$line" <<'P'
import sys
from sevsnpmeasure.ovmf import OVMF
from sevsnpmeasure.sev_hashes import SevHashes
open("table", "wb").write(SevHashes("/guest/vmlinuz", "/guest/initrd", sys.argv[1]).construct_table())
print(hex(OVMF("/guest/OVMF.fd").sev_hashes_table_gpa()))
P
)
[ -n "$line" ] && [ -n "$at" ] || { echo "test setup failed"; exit 1; }
measured="$base -bios /guest/OVMF.fd -device loader,file=table,addr=$at,force-raw=on"

cp /guest/initrd changed-initrd && printf x >> changed-initrd
truncate -s 40M disk.img && mkfs.vfat -F 32 disk.img >/dev/null && mmd -i disk.img ::/EFI ::/EFI/BOOT
mcopy -i disk.img "$(find /usr -iname 'shell*.efi' | head -1)" ::/EFI/BOOT/BOOTX64.EFI
cp disk.img disk2.img
cp /src/hostile.asl . && iasl hostile.asl >/dev/null 2>&1

run() { name=$1; shift; timeout 45 "$@" > "$name.log" 2>&1; }
run published $measured -kernel /guest/vmlinuz -initrd /guest/initrd -append "$line" &
run changed-line $measured -kernel /guest/vmlinuz -initrd /guest/initrd -append "$line debug" &
run changed-program $measured -kernel /guest/vmlinuz -initrd changed-initrd -append "$line" &
wait
run own-disk $measured -drive if=none,id=d,format=raw,file=disk.img -device virtio-blk-pci,drive=d &
run own-disk-control $base -bios /guest/OVMF.fd -drive if=none,id=d,format=raw,file=disk2.img -device virtio-blk-pci,drive=d &
run tables $base -kernel /guest/vmlinuz -initrd /guest/initrd -append "console=ttyS0 panic=-1 efi=noruntime" -acpitable file=hostile.aml &
wait

failed=0
expect() { # name, yes or no, text, what it shows
  if grep -aq "$3" "$1.log"; then got=yes; else got=no; fi
  if [ $got = "$2" ]; then echo "ok    $4"; else echo "FAIL  $4"; tail -c 600 "$1.log"; failed=1; fi
}
expect published yes "guest:" "the published guest starts"
expect changed-line no "guest:" "a changed kernel command line does not start"
expect changed-program no "guest:" "a changed program does not start"
expect own-disk-control yes "Interactive Shell" "(control: without our measurement the owner's disk does start)"
expect own-disk no "Interactive Shell" "with our measurement the owner's disk does not start"
expect tables yes "HOSTILE" "(control: the owner's ACPI code is loaded)"
expect tables yes "tried to reach memory; refused" "the owner's ACPI code cannot reach memory"
expect tables no "Fatal" "the owner's ACPI code did not write"
exit $failed
