# Build environment of the Modular Container OS ISO (see ../build.sh). It replaces
# mkosi's tools tree: everything mkosi runs comes from this image. mkosi.key is not
# part of it, the project directory is bind-mounted at run time.
#
# Built by ../prepare.sh from the latest Tumbleweed packages (no history
# snapshots), next to the package set it fetches; the build folder keeps a
# "docker save" of it, which ../build.sh loads (see docs/package-mirror.md).
FROM opensuse/tumbleweed:latest

# Only the Tumbleweed oss repository; dup brings the base image to its latest state
# (Some of these libraries are only loaded at run time by systemd's tools, so
# nothing depends on them: libtss2 for "systemd-measure sign" in ukify, for example.)
# go: ../prepare.sh downloads the Go modules of ../tui into the build folder (the
# image's mcos-tui is compiled with the go package of BuildPackages=).
RUN zypper --non-interactive removerepo --all \
 && zypper --non-interactive addrepo \
        https://download.opensuse.org/tumbleweed/repo/oss/ oss \
 && zypper --non-interactive refresh \
 && zypper --non-interactive dup --no-recommends --allow-vendor-change \
 && zypper --non-interactive install --no-recommends \
        btrfsprogs \
        ca-certificates-mozilla \
        cpio \
        createrepo_c \
        diffutils \
        distribution-gpg-keys \
        dosfstools \
        e2fsprogs \
        erofs-utils \
        file \
        findutils \
        gawk \
        git-core \
        go \
        grub2-common \
        keyutils \
        kmod \
        libcryptsetup12 \
        libfido2 \
        libseccomp2 \
        libtss2-tcti-device0 \
        mtools \
        openssl \
        pkcs11-provider \
        policycoreutils \
        python3 \
        python3-pefile \
        sbsigntools \
        sed \
        squashfs \
        systemd \
        systemd-container \
        systemd-experimental \
        systemd-ukify \
        tar \
        tpm2.0-tools \
        udev \
        which \
        xfsprogs \
        xz \
        zstd \
 && zypper clean --all

# The packaged mkosi is older; this commit is the tested one
ARG MKOSI_COMMIT=78362ba193cac046a0351c7d33af86bbd0e9cfc6
RUN git clone https://github.com/systemd/mkosi /opt/mkosi \
 && git -C /opt/mkosi checkout --quiet "$MKOSI_COMMIT" \
 && ln -s /opt/mkosi/bin/mkosi /usr/local/bin/mkosi

WORKDIR /work
