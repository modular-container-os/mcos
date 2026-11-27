#!/bin/bash
# Build the Modular Container OS ISO from a build folder made by ./prepare.sh (see
# docs/package-mirror.md). The only thing needed on the host is Docker. The build
# is offline: it runs in the builder image saved in the folder and installs only
# the packages in the folder.
#
# Usage: ./build.sh DIR [MKOSI-OPTION...]   e.g. ./build.sh /srv/mcos/next --image-version=0.11.1
#        ./build.sh --shell DIR             open a shell in the build container (online)
#
# The verity signing key (mkosi.key, mkosi.crt) is generated if there is none yet.
#
# - DIR/builder.tar.gz is checked against SOURCE and loaded ("docker load") as
#   mcos-builder:<id>.
# - Before the build, the RPMs in DIR are checked against DIR/lock. The folder is
#   mounted read-only at /mirror, which the build's repository file
#   mkosi.sandbox/etc/zypp/repos.d/mkosi.repo points to.
# - --network=none: a package that is not in the folder fails the build instead of
#   coming quietly from the internet.
# - --local-mirror=: mkosi's package manager sandbox doesn't see /mirror, this
#   bind-mounts the folder.
# - --build-sources=: the folder's Go modules (gomod/) for mcos-tui, built by
#   mkosi.build.chroot.
# - After the build, the image's packages are compared with the fetch build's
#   (DIR/manifest.json).
# - State stays off the container's overlay file system: mkosi.output, mkosi.cache
#   and mkosi.pkgcache in the project directory.
# - --tools-tree=: the container is the tools tree. mkosi.conf keeps ToolsTree=yes
#   for "mkosi box" on the host (QEMU of the tests in tests/).
set -euo pipefail

script=$(readlink -f "$0")

usage() {
    sed -n '2,/^set -eu/{/^#/s/^# \{0,1\}//p}' "$script"
}

die() {
    echo "Error: $*" >&2
    exit 1
}

shell=0
if [[ ${1-} == --shell ]]; then
    shell=1
    shift
fi
case ${1-} in
    -h | --help) usage; exit 0 ;;
    "" | -*) usage >&2; exit 2 ;;
esac
[[ -d $1 ]] || die "Build folder $1 not found (make it with ./prepare.sh $1)"
dir=$(realpath -- "$1")
shift

cd "${script%/*}"
. docker/common.sh

[[ -f $dir/SOURCE ]] || die "$dir is not a build folder (no SOURCE): make it with ./prepare.sh"
id=$(sed -n 's/^id=//p' "$dir/SOURCE")
sum=$(sed -n 's/^builder_sha256=//p' "$dir/SOURCE")
[[ -n $id && -n $sum ]] || die "$dir/SOURCE has no id= or builder_sha256=: run ./prepare.sh --force $dir"
[[ -f $dir/builder.tar.gz ]] || die "$dir/builder.tar.gz (the builder image) not found"
# The folder's Go modules (gomod/) are those of tui/go.sum at prepare time
gosum=$(sed -n 's/^go_modules=.* tui\/go.sum \([0-9a-f]*\)$/\1/p' "$dir/SOURCE")
[[ $gosum == "$(sha256sum <tui/go.sum | cut -d' ' -f1)" ]] ||
    die "tui/go.sum changed since $dir was prepared (other Go modules): run ./prepare.sh --force $dir"

echo "Loading the builder image of $id from $dir"
(cd "$dir" && echo "$sum  builder.tar.gz" | sha256sum --check --quiet --strict) ||
    die "$dir/builder.tar.gz doesn't match its sha256 in SOURCE"
image=$IMAGE:$id
docker load --quiet --input "$dir/builder.tar.gz"
docker image inspect "$image" >/dev/null 2>&1 || die "$dir/builder.tar.gz holds no image $image"

if ((shell)); then
    in_container "$image" default "$dir" ro "" 'exec bash'
    exit
fi

mkdir -p mkosi.output mkosi.cache mkosi.pkgcache

in_container "$image" none "$dir" ro "mkosi.output mkosi.cache mkosi.pkgcache" '
    . docker/mirror.sh
    id=$1
    shift
    check_lock
    mkosi --tools-tree= --workspace-directory=/workspace \
        --local-mirror=file:///mirror \
        "$(build_sources /mirror/gomod)" \
        --environment=MCOS_PACKAGES="$id" \
        --manifest-format=json \
        "$@" -f build
    rc=$?
    rmdir .gomod 2>/dev/null # mount point of build_sources
    ((rc == 0)) || exit $rc

    manifest=$(ls -t mkosi.output/mcos-*.manifest | head -n1)
    if ! diff=$(diff <(manifest_packages /mirror/manifest.json) <(manifest_packages "$manifest")); then
        echo "$diff" >&2
        die "The packages of $manifest differ from the build folder'"'"'s manifest.json (< fetch, > build). Changed Packages=? Then run ./prepare.sh again."
    fi
    echo "Built from package set $id: same packages as the fetch build"' "$id" "$@"
