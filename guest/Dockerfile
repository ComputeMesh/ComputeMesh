# Builds the virtual machine that confidential jobs run in, and the measurements
# customers compare a machine with. Every input is pinned, so anyone gets the
# same files. Run guest/build.sh from the repository.
FROM debian@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c AS base
RUN rm /etc/apt/sources.list.d/debian.sources \
 && for s in "debian trixie" "debian trixie-updates" "debian-security trixie-security"; do set -- $s; \
      echo "deb [check-valid-until=no signed-by=/usr/share/keyrings/debian-archive-keyring.pgp] http://snapshot.debian.org/archive/$1/20261228T000000Z $2 main"; \
    done > /etc/apt/sources.list \
 && apt-get -o Acquire::Retries=5 update -q

FROM base AS kernel
RUN apt-get -o Acquire::Retries=5 install -yq --no-install-recommends gcc make bc bison flex libelf-dev libssl-dev libc6-dev xz-utils patch perl
WORKDIR /src
ADD --checksum=sha256:d11c81147c62c5e79497a5b21c53e157cc76ffca768b677f52d8433664896536 https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-6.18.71.tar.xz linux.tar.xz
RUN tar -xf linux.tar.xz --strip-components=1 && rm linux.tar.xz
COPY guest/acpi-memory.patch guest/kernel.config /
RUN patch -p1 < /acpi-memory.patch && make -s ARCH=x86_64 tinyconfig \
 && ./scripts/kconfig/merge_config.sh -m .config /kernel.config >/dev/null && make -s ARCH=x86_64 olddefconfig \
 && grep -E '^(# )?CONFIG_' /kernel.config | while read -r want; do \
      name=$(echo "$want" | grep -oE 'CONFIG_[A-Z0-9_]+'); \
      case $want in "#"*) ! grep -q "^$name=" .config;; *) grep -qxF "$want" .config;; esac || echo "$want"; \
    done > /unmet && cat /unmet && test ! -s /unmet
ENV KBUILD_BUILD_TIMESTAMP="2026-01-01 00:00:00 UTC" KBUILD_BUILD_USER=mesh KBUILD_BUILD_HOST=mesh KBUILD_BUILD_VERSION=1 SOURCE_DATE_EPOCH=1767225600
RUN make -s ARCH=x86_64 -j2 bzImage && install -D -m 644 arch/x86/boot/bzImage /out/vmlinuz && install -m 644 .config /out/kernel.config

FROM golang@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS init
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/guest cmd/guest
COPY internal/guest internal/guest
COPY internal/confidential internal/confidential
# What customers compare with cannot be inside what is compared.
RUN echo '{}' > internal/confidential/measurements.json \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOTOOLCHAIN=local go build -trimpath -buildvcs=false -ldflags "-s -w -buildid=" -o /root-disk/init ./cmd/guest
# An archive with one program, its times and owner fixed.
RUN apt-get update -q && apt-get install -yq --no-install-recommends cpio
RUN mkdir -p /out && cd /root-disk && mkdir proc sys dev image && chmod 755 . init proc sys dev image \
 && touch -h -d @1767225600 init proc sys dev image . \
 && printf 'dev\nimage\ninit\nproc\nsys\n' | cpio --quiet -o -H newc -R 0:0 --reproducible > /out/initrd

FROM base AS measure
RUN apt-get -o Acquire::Retries=5 install -yq --no-install-recommends python3 python3-cryptography unzip
ADD --checksum=sha256:050c4ad292c782bbb623c13e4519536297d97ac5663af23cd617f713ad4292dd https://snapshot.debian.org/file/a34ea7ab4c00d47b56da3654dc509cecea3976a6 /ovmf.deb
ADD --checksum=sha256:feda1aebe69dcbf38e9c636ed1d082bb7dc741fc6969f197d39faddb72b2762d https://files.pythonhosted.org/packages/py3/s/sev-snp-measure/sev_snp_measure-0.0.13-py3-none-any.whl /measure.whl
RUN dpkg-deb -x /ovmf.deb /ovmf && unzip -q /measure.whl -d /measure && mkdir /out && install -m 644 /ovmf/usr/share/ovmf/OVMF.amdsev.fd /out/OVMF.fd
COPY --from=kernel /out/vmlinuz /out/
COPY --from=init /out/initrd /out/
COPY guest/measure.py internal/confidential/evidence.go /
RUN PYTHONPATH=/measure python3 /measure.py /out /evidence.go > /out/release.json

FROM scratch
COPY --from=measure /out/ /
