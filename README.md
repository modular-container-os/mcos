# Modular Container OS

Modular Container OS (MCOS) is an image-based Linux server OS built with
[mkosi](https://github.com/systemd/mkosi) from openSUSE Tumbleweed packages. It boots
with systemd-boot and a unified kernel image (UEFI only), has a read-only, signed
`/usr`, and updates atomically between two `/usr` slots (A/B).

## Build

All you need is Docker. A build takes two steps, both in a container (see
`docker/Dockerfile`), around one **build folder** that holds everything the build
needs (see [docs/package-mirror.md](docs/package-mirror.md)):

```bash
./prepare.sh /srv/mcos/next
./build.sh /srv/mcos/next
```

`./prepare.sh DIR` (online) builds the builder image from the latest Tumbleweed
packages (`https://download.opensuse.org/tumbleweed/repo/oss/`), downloads the
latest packages of the image into `DIR`, and saves the builder image there as
`builder.tar.gz`. `DIR` must be empty; `--force` replaces an earlier build folder.

`./build.sh DIR` (offline) loads the builder image from `DIR`, checks the packages
against `DIR/lock`, and builds the ISO from those packages only. The same folder
gives the same image, also on another host.

The ISO ends up in `mkosi.output/mcos-<version>.iso`. The version is
`ImageVersion=` in `mkosi.conf`.

- `./build.sh DIR --image-version=1.0.0` builds another version.
- `./build.sh --shell DIR` opens a shell in the build container.

Other options are passed on to mkosi. Internet access is needed only for
`./prepare.sh`.

### Signing key

`/usr` is signed with `mkosi.key` / `mkosi.crt`. `./build.sh` generates them on the
first run. They are not in git, so keep a backup and use the same key for all
releases.

## Install

Boot the ISO on a UEFI machine with Secure Boot off (Hyper-V: Generation 2 VM). The
installer only asks for the target disk, and erases that disk. The first boot asks
for keyboard layout, language, timezone, an administrator user, network and NTP server.
root is locked; the administrator has passwordless `sudo`.

## Update

Attach the ISO of the new version (or write it to a USB stick), then:

```bash
sudo mcos-update
```

Detach the ISO and reboot. If the new version has failed units, the system reboots
and after 3 failed tries falls back to the previous version.

- `mcos-update --status` shows the installed versions.
- `mcos-update --rollback` makes the other version the default.

## Extensions

The base OS carries no workload-specific packages. A workload such as RKE2 or Docker
is meant to come as a system extension (systemd-sysext, an overlay on `/usr`) that
brings its own dependencies, e.g. for RKE2 with Longhorn: `open-iscsi`, `nfs-client`
and `cryptsetup`. Kernel modules (`iscsi_tcp`, `nfs`, `dm_crypt`) stay in the base
kernel. An extension:

- is built from the same pinned package set as the base, with a matching
  `extension-release` file;
- only carries `/usr` and `/opt`, so it creates what its packages expect in `/etc`
  and `/var` through its own `tmpfiles.d` entries (e.g. `/etc/iscsi`);
- ships its units enabled (`*.wants/` links); after merging, `systemctl daemon-reload`,
  `systemd-sysusers` and `systemd-tmpfiles --create` have to run.

## Layout

| Path | Content |
| --- | --- |
| `build.sh`, `docker/` | Container build |
| `prepare.sh`, `sources/` | Preparing a build folder: the packages, their upstream repository and signing key, the builder image |
| `mkosi.sandbox/` | Repository file of the build: the build folder at `/mirror` |
| `docs/` | Design notes |
| `mkosi.conf`, `mkosi.*` | Image definition and build scripts |
| `mkosi.repart/` | Partitions of the ISO |
| `mkosi.extra/` | Files added to the image: installer, first boot, `mcos-update`, partition layout and update definitions of the installed system |
| `bootmenu/` | Boot menu pieces of the ISO |
| `tests/` | Local KVM test drivers |

## Tests

The scripts in `tests/` run QEMU through `mkosi box`, so they need mkosi on the host
(`ToolsTree=yes` in `mkosi.conf` provides QEMU). Run them from the project directory.
