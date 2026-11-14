# Sourced by ../build and ../fetch-packages (from the project directory): the
# mcos-builder container (Dockerfile) that both run in.

IMAGE=mcos-builder

# The local package folder (docs/package-mirror.md): MCOS_MIRROR_DIR, by default
# mirror/ in the project (not in git). It holds one folder per package set,
# <id>/, and is mounted at /mirror in the container.
MIRROR_DIR=$(realpath -m "${MCOS_MIRROR_DIR:-mirror}")

# ensure_image REFRESH: build the container image if it's missing, or again if
# REFRESH is 1 (same result while the Dockerfile's snapshot is still online)
ensure_image() {
    if (($1)); then
        docker build --pull --no-cache -t "$IMAGE" docker
    elif ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
        docker build -t "$IMAGE" docker
    fi
}

# in_container NETWORK MIRROR PATHS SCRIPT [ARG...]: run the bash SCRIPT with ARGs
# in the container, the project directory mounted at /work. NETWORK is a Docker
# network ("default", or "none" for the offline build). MIRROR is how MIRROR_DIR
# is mounted at /mirror: "rw", "ro", or "" for not at all.
# - --privileged: mkosi's sandbox mounts /proc etc. in new namespaces, which
#   Docker's seccomp profile and masked /proc don't allow. It also lifts the
#   SELinux confinement of the bind mount.
# - The temporary workspace (which mkosi doesn't allow in the project directory)
#   is a Docker volume, off the container's overlay file system.
# - The verity signing key (mkosi.key, mkosi.crt) is generated if there is none.
# - Everything runs as root in the container: PATHS (and the key) are handed
#   back to the caller afterwards, also after a failure, and SCRIPT's exit code
#   is kept.
in_container() {
    local network=$1 mirror=$2 paths=$3 script=$4
    shift 4
    local run=(docker run --rm --privileged --network="$network"
        --volume "$PWD:/work" --volume mcos-workspace:/workspace --workdir /work
        --env OWNER="$(id -u):$(id -g)" --env CHOWN="$paths"
        --env BUILDER_IMAGE="$(docker image inspect --format '{{.Id}}' "$IMAGE")")
    if [[ -n $mirror ]]; then
        mkdir -p "$MIRROR_DIR"
        run+=(--volume "$MIRROR_DIR:/mirror:$mirror")
    fi
    [[ -t 0 ]] && run+=(--interactive --tty)

    "${run[@]}" "$IMAGE" bash -c '
        [[ -e mkosi.key ]] ||
            mkosi --genkey-common-name="Modular Container OS verity key" --genkey-valid-days=3650 genkey ||
            exit
        bash -c "$1" bash "${@:2}"
        rc=$?
        for p in $CHOWN mkosi.key mkosi.crt; do
            [[ -e $p ]] && chown -R "$OWNER" "$p"
        done
        exit $rc' bash "$script" "$@"
}
