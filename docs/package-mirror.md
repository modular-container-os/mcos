# Pinned packages: the local package folder

Roadmap step 3. Status: implemented for openSUSE Tumbleweed. Open items are at the
end ([Next steps](#5-next-steps)).

## 1. Goal

A MOCS version is built from a fixed, stored package set. Fetching packages
(online) and building the image (offline) are separate steps. The package set has
an ID (`tw-<snapshot>`) that is recorded in git (the build's repository file) and
in the image (`MOCS_PACKAGES=` in `/usr/lib/os-release`). The packages themselves
are never in git.

```bash
./fetch-packages                    # online: latest snapshot → <package folder>/tw-<snapshot>/
./fetch-packages --snapshot=20261111
./build                             # offline: only the packages of the set the repository file names
MOCS_MIRROR_DIR=/srv/mocs-packages ./fetch-packages   # package folder somewhere else
```

**Package folder:** `MOCS_MIRROR_DIR`, by default `mirror/` in the project (ignored
by git as a whole). It holds one folder per package set, `<id>/`, and both scripts
mount it at `/mirror` in the container, so nothing in git depends on where it is on
the host.

Decisions:

- Package sources are own repository files in `mkosi.sandbox/etc/zypp/repos.d/`.
- A separate script, `./fetch-packages`, fetches the RPMs into a local folder and
  writes the repository file, the only pointer to the latest package set; the build
  uses only that folder.
- The package folder is not part of git (it may live elsewhere later).
- The builder container is pinned too.
- Leap and SLES are out for now, until they ship systemd 261 ([section 6](#6-leap--sles-out-for-now)).

## 2. How packages got into the build before (mkosi commit 78362ba)

Paths like `mkosi/installer/zypper.py` are relative to the mkosi source at that
commit (`/opt/mkosi` in the builder container, `MKOSI_COMMIT` in `docker/Dockerfile`).

| Consumer | Packages | Source |
| --- | --- | --- |
| Builder container `docker/Dockerfile` | ~40 tools (zypper, systemd-repart/ukify 261, mtools, createrepo_c …) | was `opensuse/tumbleweed:latest` + `zypper dup`, unpinned. Stays separate from the image packages: these tools build the image, they aren't in it |
| Image `/usr` | `Packages=` in `mkosi.conf`, plus `filesystem` and `openSUSE-release`, which mkosi adds (`mkosi/distribution/opensuse.py`, `install()`), plus dependencies | zypper inside mkosi's sandbox |
| Build overlay for `mkosi.build.chroot` | `BuildPackages=` (gcc, gnu-efi, systemd-ukify, systemd-boot, glibc-i18ndata) | same repositories |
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
  `Snapshot=` alone is therefore not a lasting pin, which is why the RPMs are stored.

## 3. Design

```
./fetch-packages (online)                                        ./build (offline, --network=none)
sources/tumbleweed.repo ──► throwaway mkosi build, ──► /mirror/<id>/ ─────► mkosi.sandbox/.../mkosi.repo
  history/<snapshot>        empty package cache        rpms/, repodata/      baseurl=file:///mirror/<id>
                                                       lock, manifest.json   ──► ISO, MOCS_PACKAGES=<id>
                                                       keys/, SOURCE
```

### Fetch: `./fetch-packages [--snapshot=yyyymmdd] [--force]`

Runs in the mocs-builder container, with network.

- **Source repository file:** `sources/tumbleweed.repo`, tracked in git. Its
  `baseurl` is the history snapshot (default: `history/latest`). It sets
  `keeppackages=1` and `gpgcheck=1`, with `gpgkey=file:///etc/pki/rpm-gpg/…`; the
  key comes from `sources/keys/` (`RPM-GPG-KEY-openSUSE-Tumbleweed`, fingerprint
  `AD48 5664 E901 B867 051A B15F 35A2 F86E 29B7 00A4`, the same as the snapshot's
  `repomd.xml.key`).
- **Resolution: mkosi does it.** The script runs a full `mkosi build` with
  - its own sandbox tree holding the source repository file as `mkosi.repo` and the
    key: `--sandbox-tree= --sandbox-tree=<tmp>/sandbox`. The empty value first
    resets the list, so the project's `mkosi.sandbox/` (the build's repository
    file) is not used. Without it, both trees are copied in, `mkosi.sandbox/` first;
  - a new, empty package cache, cache and output directory (`.fetch-<id>/` in the package folder);
  - `--manifest-format=json`.

  The image, the build overlay and the initrd then resolve exactly as in a real
  build. Afterwards the cache holds all the RPMs; the built image is discarded. A
  separate list for `zypper --download-only` would slowly drift away from mkosi's
  implicit packages and the initrd list.
- **Output `<id>/` in the package folder:**
  - `rpms/*.rpm`, plus `repodata/` from `createrepo_c` (timestamps set to the
    snapshot date)
  - `keys/`
  - `manifest.json`: the fetch build's mkosi manifest. The script checks that every
    package in it has an RPM in the folder.
  - `lock`: one line per RPM, `name-epoch:version-release.arch sha256 rpms/<file>`
  - `SOURCE`: snapshot, URL, date of the fetch, builder image ID and its snapshot,
    mkosi commit
- **ID:** `tw-<snapshot>`, for example `tw-20261111`.
- Finally it writes the build's repository file with the keys. That file is the
  only pointer to the package set; there is no separate ID file.

### Build: `./build`

- **Repository file:** `mkosi.sandbox/etc/zypp/repos.d/mkosi.repo`, written by
  `./fetch-packages`: repository `mocs-mirror`, `baseurl=file:///mirror/<id>`,
  `repo_gpgcheck=0` (the repodata is made locally and not signed; the lock covers
  it), `pkg_gpgcheck=1` (the RPMs keep their openSUSE signatures),
  `gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-openSUSE-Tumbleweed`. The key is
  copied to `mkosi.sandbox/etc/pki/rpm-gpg/`.
- **Folder visible in the sandbox:** mkosi's package manager sandbox does not see
  `/work` or `/mirror` (only `/usr`, an `/etc` overlay with the sandbox tree, `/home`
  read-only …, `mkosi/run.py`, `sandbox_cmd()`). `./build` therefore passes
  `--local-mirror=file:///mirror/<id>`, and mkosi bind-mounts that path
  read-only (`mkosi/installer/__init__.py`, `mounts()`). The project's `mkosi.repo`
  still wins, because mkosi's own file is only written when none exists. With
  `LocalMirror=` set, mkosi also skips its own key lookup.
- **Key location:** `fetch_gpgkeys()` checks the `gpgkey=file://` paths in a sandbox
  *without* that mount, so the key has to be in the sandbox tree (`/etc/pki/rpm-gpg/`),
  not under `/mirror/`. No `RepositoryKeyCheck=no` is needed.
- **Initrd:** `SandboxTrees=` and `LocalMirror=` have universal scope, so the default
  initrd sub-image uses the same repository file and mount.
- **Which ID:** the `baseurl` of the repository file. `./build` checks that this set
  is in the package folder (mounted read-only) and checks every RPM against its
  `lock` (same files, same sha256), and stops on a mismatch.
- **Offline:** the container runs with `docker run --network=none`. Any access to an
  online repository then fails instead of quietly mixing packages. (`./build --shell`
  and `./build --refresh` stay online.)
- **Check after the build:** the image's manifest (`mkosi.output/mocs-<version>.manifest`)
  must list the same packages and versions as `<id>/manifest.json`; if
  `Packages=` changed, run `./fetch-packages` again.
- **ID in the image:** `MOCS_PACKAGES=<id>` in `/usr/lib/os-release`
  (`mkosi.postinst.chroot`, ID passed with `--environment=`), shown by
  `mocs-update --status`.

### Builder container

- **Base image:** pinned by digest, `opensuse/tumbleweed@sha256:…` in `docker/Dockerfile`.
- **Packages:** installed from a Tumbleweed history snapshot (`ARG SNAPSHOT=`) with
  `zypper dup --allow-downgrade` instead of an unpinned `zypper dup`.
- That snapshot is independent from the package set. To move both, change `SNAPSHOT=`, run
  `./build --refresh` and `./fetch-packages`.
- The snapshot disappears after about 3 weeks, after which the Dockerfile can no
  longer be built. A release therefore also keeps the built image:
  `docker save mocs-builder | zstd > mocs-builder-<version>.tar.zst`
  (`zstd -dc … | docker load` restores it).

### Git and releases

- Tracked: `sources/` and `mkosi.sandbox/` (the repository file names the package set).
- Not in git: the package folder, including each set's `lock`, `SOURCE`,
  `manifest.json` and `keys/`; they travel with the set. `mirror/` is ignored.
- A release is the git tag, plus next to the ISO a tarball of the package set
  (`tar -C "${MOCS_MIRROR_DIR:-mirror}" -cf - <id> | zstd > mocs-packages-<id>.tar.zst`)
  and the builder image. Unpacking the set into any package folder and loading the
  builder image on another host gives the same build offline.

## 4. Verified (2026-11-14, snapshot 20261111)

- Builder: `docker/Dockerfile` pinned to the base image digest and snapshot
  20261111; it builds, with systemd 261.4, and zypper lists only the snapshot repository.
- `./fetch-packages --snapshot=20261111`: 274 RPMs, 371 MB in `tw-20261111/`
  (image, build overlay and initrd: gcc, gnu-efi-devel, kernel-default,
  filesystem, openSUSE-release are all there). Every package in the manifest has its RPM.
- `./build` with `--network=none` succeeds. zypper sees only the repository
  `MOCS packages tw-20261111`, and the main image and the default initrd both
  import the key from the sandbox tree. The image manifest (221 packages) equals the
  fetch manifest.
- A second `./build` on the same ID gives identical package versions.
- A second fetch of the same snapshot into a package folder outside the project
  (`MOCS_MIRROR_DIR`) gives a byte-identical `lock`, and `./build` from that folder
  succeeds offline.
- The lock check stops the build before mkosi runs when a checksum differs, when
  there is an RPM that isn't in the lock, or when the set the repository file names
  isn't in the package folder.
- The ISO's `/usr/lib/os-release` has `MOCS_PACKAGES=tw-20261111`.
- With `keeppackages=0`, the local repository leaves no copies in `mkosi.pkgcache/`.
- Not tested yet: install and update in a VM (see below).

## 5. Next steps

- KVM install and update test with `tests/` (needs mkosi on the host), then a
  Hyper-V test.
- Later: the docker and RKE2 sysexts (roadmap step 6) take their packages from the
  same folder (add their packages to the fetch build, or a second fetch run).
- First release with a package set: git tag plus the package set and builder
  image tarballs (see [Git and releases](#git-and-releases)).

## 6. Leap / SLES: out for now

- **Why:** Leap 16.0 ships systemd 257.13 (checked 2026-11-14), and its packages are
  mostly SLES 16 binaries. MOCS needs systemd >= 261 for systemd-sysinstall,
  sysupdate partition transfers, `bootctl link` with boot counting, and
  `systemd.image_filter`.
- Also missing in Leap 16.0: systemd-ukify, gnu-efi, veritysetup.
- **When to revisit:** once they move to systemd 261. Then a source repository file
  per distribution is enough, because the design above doesn't depend on the source.
- **What a revisit involves:**
  - `Release=` and the release package
  - moving the EFI builds from `mkosi.build.chroot` into the builder container
  - SCC access and licensing for SLES
