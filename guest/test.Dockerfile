# Boots the built guest in QEMU without memory encryption. See guest/test.sh.
FROM debian@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c
RUN apt-get update -q && apt-get install -yq --no-install-recommends qemu-system-x86 ca-certificates acpica-tools mtools dosfstools efi-shell-x64 python3 python3-cryptography
ADD --checksum=sha256:feda1aebe69dcbf38e9c636ed1d082bb7dc741fc6969f197d39faddb72b2762d https://files.pythonhosted.org/packages/py3/s/sev-snp-measure/sev_snp_measure-0.0.13-py3-none-any.whl /measure.whl
RUN python3 -m zipfile -e /measure.whl /measure
