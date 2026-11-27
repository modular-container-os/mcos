# Pinned packages: the build folder

[Roadmap](roadmap.md) step 3. Status: implemented for openSUSE Tumbleweed. Open
items are at the end ([Next steps](#5-next-steps)).

## 1. Goal

A MCOS version is built from a fixed, stored package set and a stored builder
image, together in one **build folder**. Preparing it (online) and building the
image (offline) are separate steps. The package set has an ID (`tw-<version>`,
the version of `openSUSE-release`, i.e. the Tumbleweed snapshot it was taken
from) that is recorded in the folder and in the image (`MCOS_PACKAGES=` in
`/usr/lib/os-release`). Neither the packages nor the builder image are in git.

```bash
./prepare.sh /srv/mcos/next          # online: latest Tumbleweed → build folder
./build.sh /srv/mcos/next            # offline: only the packages and builder image of that folder
./prepare.sh --force /srv/mcos/next  # replace an earlier build folder
```

Decisions:

- Packages come from the latest `https://download.opensuse.org/tumbleweed/repo/oss/`,
  never from history snapshots. Pinning is done by storing, not by URL.
- `./prepare.sh DIR` builds the builder image, fetches the RPMs into `DIR` and saves
  the builder image there; `./build.sh DIR` uses only that folder.
- The build's repository file is static and points to `/mirror`, where `./build.sh`
  mounts the folder: git doesn't say which package set is used, the folder does.
- Build folders are not part of git (they can live anywhere).
- Leap and SLES are out for now, until they ship systemd 261 ([section 6](#6-leap--sles-out-for-now)).

## 2. How packages got into the build before (mkosi commit 78362ba)

Paths like `mkosi/installer/zypper.py` are relative to the mkosi source at that
commit (`/opt/mkosi` in the builder container, `MKOSI_COMMIT` in `docker/Dockerfile`).

| Consumer | Packages | Source |
| --- | --- | --- |
| Builder container `docker/Dockerfile` | ~40 tools (zypper, systemd-repart/ukify 261, mtools, createrepo_c …) | was `opensuse/tumbleweed:latest` + `zypper dup`, unpinned. Stays separate from the image packages: these tools build the image, they aren't in it |
| Image `/usr` | `Packages=` in `mkosi.conf`, plus `filesystem` and `openSUSE-release`, which mkosi adds (`mkosi/distribution/opensuse.py`, `install()`), plus dependencies | zypper inside mkosi's sandbox |
| Build overlay for `mkosi.build.chroot` | `BuildPackages=` (go, gcc, gnu-efi, systemd-ukify, systemd-boot, glibc-i18ndata) | same repositories |
| Default initrd | mkosi's list `mkosi/resources/mkosi-initrd/mkosi.conf.d/opensuse.conf` + kernel modules | same repositories |

- **Repositories:** mkosi writes `/etc/zypp/repos.d/mkosi.repo` in its sandbox
  (`mkosi/installer/zypper.py`, `setup()`): Tumbleweed `oss` and `oss-update` from
  download.opensuse.org, with `gpgcheck=1` and `keeppackages=1`.
- **Overriding them:** mkosi only writes that file when it's missing. So
  `mkosi.sandbox/etc/zypp/repos.d/mkosi.repo` in the project replaces all default
  repositories. `mkosi.sandbox/` is picked up automatically.
- **GPG keys:** when keys aren't cached yet (`mkosi.cache/*.keyring.cache`), mkosi
  imports the `gpgkey=file://…` entries of the sandbox's repository files
  (`opensuse.py`, `fetch_gpgkeys()`).
- **Package cache:** `mkosi.pkgcache/` piles up RPMs over builds (489 RPMs, 720 MB on
  one build host on 2026-11-14), so it isn't a pinned set.
- **No pin:** every build took the latest Tumbleweed.
- **Tumbleweed history:** `download.opensuse.org/history/<yyyymmdd>/tumbleweed/repo/oss`
  holds only about 3 weeks (20 snapshots, 20261021 to 20261111 on 2026-11-14).
  `Snapshot=` alone is therefore not a lasting pin. The first version of this design
  fetched from those snapshots; now `./prepare.sh` takes the latest packages and the
  build folder stores them, so snapshots aren't used at all.

## 3. Design

```
./prepare.sh DIR (online)                                            ./build.sh DIR (offline, --network=none)
docker/Dockerfile ──► mcos-builder:prepare (latest repo/oss) ─┐       docker load DIR/builder.tar.gz
sources/tumbleweed.repo ──► throwaway mkosi build in it, ─────┼─► DIR/  ──► mcos-builder:<id>
  tumbleweed/repo/oss       empty package cache               │  rpms/, repodata/   mounted ro at /mirror
                                                              │  lock, manifest.json, keys/   mkosi.repo: baseurl=file:///mirror
                            docker save mcos-builder:<id> ────┘  SOURCE, builder.tar.gz       ──► ISO, MCOS_PACKAGES=<id>
```

### Build folder

| File | Content |
| --- | --- |
| `rpms/*.rpm`, `repodata/` | the repository the build installs from (`createrepo_c`, timestamps set to the Tumbleweed version) |
| `lock` | one line per RPM, `name-epoch:version-release.arch sha256 rpms/<file>` |
| `manifest.json` | the fetch build's mkosi manifest |
| `keys/` | the packages' signing keys |
| `gomod/` | the Go modules of `tui/` (mcos-tui, mcos-config), as a Go module download cache (`gomod/cache/download`, about 5 MB); pinned by `tui/go.sum` in git |
| `SOURCE` | `id=`, `url=`, `fetched=` (date), `builder_image=` (image ID), `builder_os=`, `mkosi=` (commit), `go_modules=` (Go of the builder, sha256 of `tui/go.sum`), `builder_sha256=` |
| `builder.tar.gz` | `docker save` of `mcos-builder:<id>` (gzip, which `docker load` reads without extra tools) |

**ID:** `tw-<version of openSUSE-release>`, for example `tw-20261113`. The version of
Tumbleweed's release package is the snapshot date, so the ID says which Tumbleweed
state the folder holds even though it was fetched from the moving `repo/oss`.

### Prepare: `./prepare.sh [--force] DIR`

1. **Builder image:** `docker build --pull --no-cache` of `docker/Dockerfile`, tagged
   `mcos-builder:prepare`. Always fresh, because "latest" moves.
2. **Fetch**, in that image with network, `DIR` mounted read-write at `/mirror`:
   - **Source repository file:** `sources/tumbleweed.repo`, tracked in git,
     `baseurl=https://download.opensuse.org/tumbleweed/repo/oss/`, `keeppackages=1`,
     `gpgcheck=1`, with `gpgkey=file:///etc/pki/rpm-gpg/…`; the key comes from
     `sources/keys/` (`RPM-GPG-KEY-openSUSE-Tumbleweed`, fingerprint
     `AD48 5664 E901 B867 051A B15F 35A2 F86E 29B7 00A4`).
   - **Resolution: mkosi does it.** A full `mkosi build` with its own sandbox tree
     holding the source repository file as `mkosi.repo` and the key
     (`--sandbox-tree= --sandbox-tree=<tmp>/sandbox`; the empty value first resets
     the list, so the project's `mkosi.sandbox/` is not used), a new, empty package
     cache, cache and output directory (`DIR/.prepare/`), and `--manifest-format=json`.
     The image, the build overlay and the initrd then resolve exactly as in a real
     build. Afterwards the cache holds all the RPMs; the built image is discarded. A
     separate list for `zypper --download-only` would slowly drift away from mkosi's
     implicit packages and the initrd list.
   - **Go modules** (before the fetch build): `go mod download` of `tui/` from
     `proxy.golang.org` into `gomod/` with the builder's `go`, then `go mod verify`;
     only the download cache (zips and `go.mod` files) is kept. The fetch build
     compiles mcos-tui from it, which proves the folder has every module.
   - It checks that every package of the manifest has an RPM, writes `lock`,
     `repodata/` and `SOURCE`, and only then moves the result into `DIR` (with
     `--force` replacing what was there).
3. **Save:** tags the image `mcos-builder:<id>`, saves it as `DIR/builder.tar.gz` and
   adds its sha256 to `SOURCE`.

`DIR` must be empty or missing. `--force` replaces only a folder that has `SOURCE`
and `lock` (an earlier build folder), never an arbitrary non-empty directory.

### Build: `./build.sh DIR [MKOSI-OPTION...]`

- **Builder image:** checks `DIR/builder.tar.gz` against `builder_sha256=` in
  `SOURCE`, `docker load`s it and runs `mcos-builder:<id>`. It is never built here.
- **Repository file:** `mkosi.sandbox/etc/zypp/repos.d/mkosi.repo`, static and tracked:
  repository `mcos-mirror`, `baseurl=file:///mirror`, `repo_gpgcheck=0` (the repodata
  is made locally and not signed; the lock covers it), `pkg_gpgcheck=1` (the RPMs
  keep their openSUSE signatures),
  `gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-openSUSE-Tumbleweed`, the key in
  `mkosi.sandbox/etc/pki/rpm-gpg/`.
- **Folder visible in the sandbox:** mkosi's package manager sandbox does not see
  `/work` or `/mirror` (only `/usr`, an `/etc` overlay with the sandbox tree, `/home`
  read-only …, `mkosi/run.py`, `sandbox_cmd()`). `./build.sh` therefore passes
  `--local-mirror=file:///mirror`, and mkosi bind-mounts that path read-only
  (`mkosi/installer/__init__.py`, `mounts()`). The project's `mkosi.repo` still wins,
  because mkosi's own file is only written when none exists. With `LocalMirror=`
  set, mkosi also skips its own key lookup.
- **Key location:** `fetch_gpgkeys()` checks the `gpgkey=file://` paths in a sandbox
  *without* that mount, so the key has to be in the sandbox tree (`/etc/pki/rpm-gpg/`),
  not under `/mirror/`. No `RepositoryKeyCheck=no` is needed.
- **Initrd:** `SandboxTrees=` and `LocalMirror=` have universal scope, so the default
  initrd sub-image uses the same repository file and mount.
- **Lock check:** before mkosi runs, every RPM is checked against `lock` (same files,
  same sha256); the build stops on a mismatch. A folder without `gomod/` (made before
  mcos-tui) needs `./prepare.sh --force`, and so does one whose `go_modules=` sha256
  doesn't match `tui/go.sum` (Go modules added or updated since).
- **Go modules:** `--build-sources=.,/mirror/gomod:.gomod` (`build_sources` in
  `docker/mirror.sh`; setting the option replaces mkosi's default, so the project `.`
  is listed too) mounts `gomod/` at `$SRCDIR/.gomod` for `mkosi.build.chroot`. It
  builds mcos-tui and mcos-config with the `go` package of `BuildPackages=`, `GOPROXY=file://…/.gomod/cache/download`,
  `GOTOOLCHAIN=local` and `-mod=readonly`: every module is checked against `tui/go.sum`,
  nothing comes from the network.
- **Offline:** the container runs with `docker run --network=none`. Any access to an
  online repository then fails instead of quietly mixing packages. (`./build.sh --shell`
  stays online.)
- **Check after the build:** the image's manifest (`mkosi.output/mcos-<version>.manifest`)
  must list the same packages and versions as `DIR/manifest.json`; if `Packages=`
  changed, prepare a new folder.
- **ID in the image:** `MCOS_PACKAGES=<id>` in `/usr/lib/os-release`
  (`mkosi.postinst.chroot`, ID passed with `--environment=`), shown by
  `mcos-update --status`.

### Builder container

- **Base image:** `opensuse/tumbleweed:latest`, `zypper dup` against the latest
  `repo/oss` only (all other repositories removed). Not pinned by digest: the pin is
  the saved image in the build folder.
- **mkosi:** pinned by commit (`MKOSI_COMMIT` in `docker/Dockerfile`).
- Builder image and package set come from the same `./prepare.sh` run, so they are
  (nearly always) the same Tumbleweed state; `SOURCE` records both
  (`builder_os=`, `id=`).

### Git and releases

- Tracked: `sources/`, the static `mkosi.sandbox/` and `tui/go.mod`, `tui/go.sum`
  (the Go modules themselves are in the build folder).
- Not in git: build folders. `mirror/` in the project is ignored and a handy place
  for them.
- A release is the git tag, plus next to the ISO a tarball of its build folder
  (`tar -C <parent> -cf - <folder> | zstd > mcos-build-<id>.tar.zst`); it already
  contains the builder image. Unpacking it anywhere on another host and running
  `./build.sh` on it gives the same build offline.

## 4. Verified

2026-11-14, with the first, snapshot-based version of this design (snapshot 20261111).
Its scripts `./fetch-packages` and `./build` were replaced by `./prepare.sh` and
`./build.sh` (commit ed9ecdb):

- `./fetch-packages --snapshot=20261111`: 274 RPMs, 371 MB (image, build overlay and
  initrd: gcc, gnu-efi-devel, kernel-default, filesystem, openSUSE-release are all
  there). Every package in the manifest has its RPM.
- `./build` with `--network=none` succeeds. zypper sees only the local repository,
  and the main image and the default initrd both import the key from the sandbox
  tree. The image manifest (221 packages) equals the fetch manifest.
- A second build on the same set gives identical package versions; a second fetch of
  the same snapshot gives a byte-identical `lock`.
- The lock check stops the build before mkosi runs when a checksum differs or when
  there is an RPM that isn't in the lock.
- With `keeppackages=0`, the local repository leaves no copies in `mkosi.pkgcache/`.

2026-11-14, build folder version (latest `repo/oss`, then at Tumbleweed 20261111):

- `./prepare.sh mirror/next`: builder image from `repo/oss` only (`zypper lr` lists
  just that repository), 274 RPMs, ID `tw-20261111`, folder 523 MB including the
  160 MB `builder.tar.gz`.
- With `mcos-builder:tw-20261111` removed, `./build.sh mirror/next` loads it from the
  folder, passes the lock check, installs only from `MCOS build folder` with
  `--network=none`, and the image manifest equals the fetch manifest.
- A changed RPM stops the build at the lock check; a changed `builder.tar.gz` stops
  it before `docker load`. A non-empty folder that isn't a build folder is refused,
  also with `--force`.

## 5. Next steps

For this design:

- The system extensions ([roadmap step 6](roadmap.md#6-system-extensions)) take
  their packages from the same folder: add their packages to the fetch build, or
  a second fetch run.
- The first release ships its build folder as a tarball (see
  [Git and releases](#git-and-releases), [roadmap step 8](roadmap.md#8-first-release)).
- Further architectures need a build folder and builder image each
  ([roadmap step 11](roadmap.md#11-further-architectures)).

Tests, Secure Boot and network-based updates are in the [roadmap](roadmap.md).

## 6. Leap / SLES: out for now

- **Why:** Leap 16.0 ships systemd 257.13 (checked 2026-11-14), and its packages are
  mostly SLES 16 binaries. MCOS needs systemd >= 261 for systemd-sysinstall,
  sysupdate partition transfers, `bootctl link` with boot counting, and
  `systemd.image_filter`.
- Also missing in Leap 16.0: systemd-ukify, gnu-efi, veritysetup.
- **When to revisit:** once they move to systemd 261. Then a source repository file
  per distribution is enough, because the design above doesn't depend on the source.
- **What a revisit involves:**
  - `Release=` and the release package
  - moving the EFI builds from `mkosi.build.chroot` into the builder container
  - SCC access and licensing for SLES
