# Build environment of the Modular Container OS ISO (see ../build). It replaces mkosi's
# tools tree: everything mkosi runs comes from this image, from the same
# Tumbleweed packages. mkosi.key is not part of it, the project directory is
# bind-mounted at run time.
#
# Pinned (see docs/package-mirror.md): the base image by digest, the packages by a
# Tumbleweed history snapshot. download.opensuse.org keeps only about 3 weeks of
# snapshots, so a release also keeps a "docker save" of the built image.
FROM opensuse/tumbleweed@sha256:dc714bafa362b1aa58a6fd2fcea9c2469255c1fb8f4433e943e44fd61195c09c

ARG SNAPSHOT=20261111

# Only the snapshot repository; dup brings the base image to exactly that state
# (Some of these libraries are only loaded at run time by systemd's tools, so
# nothing depends on them: libtss2 for "systemd-measure sign" in ukify, for example.)
RUN zypper --non-interactive removerepo --all \
 && zypper --non-interactive addrepo \
        "https://download.opensuse.org/history/$SNAPSHOT/tumbleweed/repo/oss" snapshot \
 && zypper --non-interactive refresh \
 && zypper --non-interactive dup --no-recommends --allow-downgrade --allow-vendor-change \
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
