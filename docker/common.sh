# Sourced by ../build.sh and ../prepare.sh (from the project directory): the
# mcos-builder container (Dockerfile) that both run in.

# Image name; the tag is the package set ID (mcos-builder:tw-<version>), see
# ../prepare.sh
IMAGE=mcos-builder

# in_container IMAGE NETWORK DIR MODE PATHS SCRIPT [ARG...]: run the bash SCRIPT
# with ARGs in the container IMAGE, the project directory mounted at /work.
# NETWORK is a Docker network ("default", or "none" for the offline build). DIR
# is the build folder (docs/package-mirror.md), mounted at /mirror with MODE
# ("rw" or "ro").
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
    local image=$1 network=$2 dir=$3 mode=$4 paths=$5 script=$6
    shift 6
    local run=(docker run --rm --privileged --network="$network"
        --volume "$PWD:/work" --volume mcos-workspace:/workspace --workdir /work
        --volume "$dir:/mirror:$mode"
        --env OWNER="$(id -u):$(id -g)" --env CHOWN="$paths"
        --env BUILDER_IMAGE="$(docker image inspect --format '{{.Id}}' "$image")")
    [[ -t 0 ]] && run+=(--interactive --tty)

    "${run[@]}" "$image" bash -c '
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
