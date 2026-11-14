# Sourced in the container by ../build and ../fetch-packages: the local package
# folder, mounted at /mirror, with one folder per package set, /mirror/<id>/
# (see docs/package-mirror.md).

# The build's repository file, the only pointer to the package set
REPO_FILE=mkosi.sandbox/etc/zypp/repos.d/mkosi.repo

die() {
    echo "Error: $*" >&2
    exit 1
}

# write_lock DIR: one line per RPM in DIR/rpms/, "NEVRA SHA256 rpms/FILE", sorted
write_lock() {
    local f nevra sum
    for f in "$1"/rpms/*.rpm; do
        nevra=$(rpm -qp --nosignature --qf '%{NAME}-%{EPOCHNUM}:%{VERSION}-%{RELEASE}.%{ARCH}' "$f") ||
            return
        sum=$(sha256sum <"$f")
        echo "$nevra ${sum%% *} rpms/${f##*/}"
    done | LC_ALL=C sort
}

# check_lock ID: /mirror/ID/rpms/ holds exactly the RPMs of /mirror/ID/lock
check_lock() {
    local dir=/mirror/$1 extra
    [[ -f $dir/lock ]] || die "$1/lock not found in the package folder (MCOS_MIRROR_DIR, default mirror/). Restore $1 from its tarball, or run ./fetch-packages --snapshot=${1#tw-}."
    [[ -d $dir/repodata ]] || die "$dir/repodata not found"
    echo "Checking $(wc -l <"$dir/lock") packages of $dir against its lock"
    (cd "$dir" && awk '{ print $2 "  " $3 }' lock | sha256sum --check --quiet --strict) ||
        die "The packages in $dir don't match its lock"
    extra=$(cd "$dir" && LC_ALL=C comm -13 <(awk '{ print $3 }' lock | LC_ALL=C sort) <(ls rpms/*.rpm | LC_ALL=C sort))
    [[ -z $extra ]] || die "Packages in $dir that are not in its lock:"$'\n'"$extra"
}

# manifest_packages MANIFEST: "name version arch" of each package of a mkosi JSON
# manifest, sorted (version as rpm's NEVRA has it: epoch only if not 0). Imported
# signing keys (gpg-pubkey, no architecture) are left out, they aren't RPM files.
manifest_packages() {
    python3 -I -c '
import json, sys
for p in json.load(open(sys.argv[1]))["packages"]:
    if p["architecture"]:
        print(p["name"], p["version"], p["architecture"])
' "$1" | LC_ALL=C sort
}
