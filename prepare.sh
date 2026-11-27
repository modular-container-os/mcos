#!/bin/bash
# Prepare a build folder for a Modular Container OS build (online; see
# docs/package-mirror.md). ./build.sh DIR then builds from that folder only,
# offline.
#
# Usage: ./prepare.sh [--force] DIR
#   DIR      the build folder; created, and must be empty
#   --force  replace an earlier build folder in DIR
#
# 1. Builds the builder container image (docker/Dockerfile) from the latest
#    Tumbleweed packages.
# 2. Runs a full, throwaway mkosi build in it against sources/tumbleweed.repo
#    (the latest https://download.opensuse.org/tumbleweed/repo/oss/, no history
#    snapshots) with an empty package cache, so the image, the build overlay and
#    the default initrd resolve exactly as in a real build, and keeps the
#    downloaded RPMs.
# 3. Saves the builder image into DIR.
#
# DIR then holds:
#   rpms/, repodata/     the repository ./build.sh installs from
#   lock                 NEVRA, sha256 and file of each RPM
#   manifest.json        the fetch build's mkosi manifest
#   keys/                signing keys
#   gomod/               Go modules of tui/ (module download cache, see tui/go.sum)
#   SOURCE               ID (tw-<version of openSUSE-release>), where, when and
#                        with what it was fetched
#   builder.tar.gz       the builder image ("docker save")
set -euo pipefail

script=$(readlink -f "$0")

usage() {
    sed -n '2,/^set -eu/{/^#/s/^# \{0,1\}//p}' "$script"
}

die() {
    echo "Error: $*" >&2
    exit 1
}

# On the host: build the builder image, run this script again in it (with
# network), then save the image into the build folder
if [[ ${MCOS_IN_CONTAINER-} != 1 ]]; then
    force=0
    dir=
    for arg in "$@"; do
        case $arg in
            --force) force=1 ;;
            -h | --help) usage; exit 0 ;;
            -*) echo "Unknown option: $arg" >&2; exit 2 ;;
            *)
                [[ -z $dir ]] || { echo "Only one build folder, please: $dir $arg" >&2; exit 2; }
                dir=$arg
                ;;
        esac
    done
    [[ -n $dir ]] || { usage >&2; exit 2; }
    dir=$(realpath -m -- "$dir")

    if [[ -e $dir ]]; then
        [[ -d $dir ]] || die "$dir is not a folder"
        if [[ -n $(ls -A "$dir") ]]; then
            ((force)) || die "$dir is not empty (--force replaces an earlier build folder there)"
            # --force empties the folder: only one that ./prepare.sh made
            [[ -f $dir/SOURCE && -f $dir/lock ]] ||
                die "$dir is not empty and not a build folder (no SOURCE, lock): not replacing it"
        fi
    fi

    cd "${script%/*}"
    . docker/common.sh

    tmp_image=$IMAGE:prepare
    echo "Building the builder image from the latest Tumbleweed packages"
    docker build --pull --no-cache -t "$tmp_image" docker

    mkdir -p "$dir"
    echo "Build folder: $dir"
    in_container "$tmp_image" default "$dir" rw /mirror \
        'MCOS_IN_CONTAINER=1 ./prepare.sh "$@"' "$force"

    id=$(sed -n 's/^id=//p' "$dir/SOURCE")
    [[ -n $id ]] || die "$dir/SOURCE has no id="
    image=$IMAGE:$id
    docker tag "$tmp_image" "$image"
    docker rmi "$tmp_image" >/dev/null

    echo "Saving the builder image $image to $dir/builder.tar.gz"
    rm -f "$dir/builder.tar.gz"
    docker save "$image" | gzip >"$dir/builder.tar.gz.tmp"
    mv "$dir/builder.tar.gz.tmp" "$dir/builder.tar.gz"
    sum=$(sha256sum <"$dir/builder.tar.gz")
    echo "builder_sha256=${sum%% *}" >>"$dir/SOURCE"

    echo "Prepared $id in $dir ($(wc -l <"$dir/lock") packages, $(du -sh "$dir" | cut -f1)): ./build.sh $dir"
    exit
fi

# In the container: the build folder is mounted at /mirror
. docker/mirror.sh

force=$1
url=$(sed -n 's/^baseurl=//p' sources/tumbleweed.repo)
tmp=/mirror/.prepare

rm -rf "$tmp"
mkdir -p "$tmp"/{sandbox/etc/zypp/repos.d,sandbox/etc/pki/rpm-gpg,pkgcache,cache,output} \
    "$tmp"/new/{rpms,keys}
cp sources/tumbleweed.repo "$tmp/sandbox/etc/zypp/repos.d/mkosi.repo"
cp sources/keys/* "$tmp/sandbox/etc/pki/rpm-gpg/"

# The fetch build compiles mcos-tui from these too, so it proves they are complete
echo "Downloading the Go modules of tui/ (tui/go.sum)"
download_go_modules "$tmp/new/gomod" || die "Downloading the Go modules failed"

# --sandbox-tree= first: drop mkosi.sandbox/ (the build's repository file)
echo "Fetching the packages of a build from $url"
mkosi --tools-tree= --workspace-directory=/workspace \
    --sandbox-tree= --sandbox-tree="$tmp/sandbox" \
    "$(build_sources "$tmp/new/gomod")" \
    --package-cache-directory="$tmp/pkgcache" \
    --cache-directory="$tmp/cache" \
    --output-directory="$tmp/output" \
    --manifest-format=json \
    -f build
rmdir .gomod 2>/dev/null || true # mount point of build_sources

find "$tmp/pkgcache" -name '*.rpm' -exec mv -t "$tmp/new/rpms" {} +
compgen -G "$tmp/new/rpms/*.rpm" >/dev/null || die "The build left no packages in its package cache"
manifests=("$tmp"/output/mcos-*.manifest)
[[ ${#manifests[@]} == 1 && -f ${manifests[0]} ]] || die "Expected one manifest in $tmp/output"
cp "${manifests[0]}" "$tmp/new/manifest.json"
cp sources/keys/* "$tmp/new/keys/"
write_lock "$tmp/new" >"$tmp/new/lock"

# Every package of the image must be in the folder
missing=$(LC_ALL=C comm -23 \
    <(manifest_packages "$tmp/new/manifest.json" | awk '{ print $1 "-" $2 "." $3 }' | LC_ALL=C sort) \
    <(awk '{ n = $1; sub(/-0:/, "-", n); print n }' "$tmp/new/lock" | LC_ALL=C sort))
[[ -z $missing ]] || die "Packages of the image that were not downloaded:"$'\n'"$missing"

# The ID: the version of openSUSE-release is the Tumbleweed snapshot (YYYYMMDD)
release=$(awk '$1 ~ /^openSUSE-release-[0-9]+:/ {
    v = $1; sub(/^openSUSE-release-[0-9]+:/, "", v); sub(/-.*/, "", v); print v }' "$tmp/new/lock")
[[ $release =~ ^[0-9]{8}$ ]] || die "No openSUSE-release package with a YYYYMMDD version: '$release'"
id=tw-$release

# Repodata timestamps from the Tumbleweed version, not the fetch time
createrepo_c --quiet --revision="$(date -u -d "$release" +%s)" --set-timestamp-to-revision "$tmp/new"

cat >"$tmp/new/SOURCE" <<EOF
id=$id
url=$url
fetched=$(date -u +%FT%TZ)
builder_image=$BUILDER_IMAGE
builder_os=Tumbleweed $(. /etc/os-release && echo "$VERSION_ID")
mkosi=$(git -C /opt/mkosi rev-parse HEAD)
go_modules=$(go version) (builder), tui/go.sum $(sha256sum <tui/go.sum | cut -d' ' -f1)
EOF

# Replace the folder's contents only now that the fetch succeeded (--force)
if ((force)); then
    find /mirror -mindepth 1 -maxdepth 1 ! -name .prepare -exec rm -rf {} +
fi
mv -t /mirror "$tmp"/new/*
rm -rf "$tmp"

echo "Fetched $(wc -l </mirror/lock) packages as $id"
