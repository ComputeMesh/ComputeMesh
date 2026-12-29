"""Prints the release entry of a guest: the checksum of each file, and what the
processor will measure for each number of CPUs."""
import hashlib, json, pathlib, re, sys

from sevsnpmeasure import guest, vcpu_types
from sevsnpmeasure.sev_mode import SevMode
from sevsnpmeasure.vmm_types import VMMType

out, source = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]).read_text()


def constant(name):
    """The one place these are written down is the Go source."""
    return re.search(rf'^\s*{name}\s*=\s*"([^"]*)"', source, re.M).group(1)


files = ["OVMF.fd", "vmlinuz", "initrd"]
most = int(re.search(r"^\s*MaxCPU\s*=\s*(\d+)", source, re.M).group(1))
signature = vcpu_types.CPU_SIGS[constant("CPUModel")]
measured = {
    str(n): guest.calc_launch_digest(
        SevMode.SEV_SNP, n, signature, str(out / "OVMF.fd"), str(out / "vmlinuz"), str(out / "initrd"),
        constant("CommandLine"), 0x1, vmm_type=VMMType.QEMU).hex()
    for n in range(1, most + 1)
}
print(json.dumps({"files": {f: hashlib.sha256((out / f).read_bytes()).hexdigest() for f in files}, "measurements": measured}, indent=1))
