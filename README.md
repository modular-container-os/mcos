# Modular Container OS

Modular Container OS (MCOS) is an image-based Linux server OS built with
[mkosi](https://github.com/systemd/mkosi) from openSUSE Tumbleweed packages. It boots
with systemd-boot and a unified kernel image (UEFI only), has a read-only, signed
`/usr`, and updates atomically between two `/usr` slots (A/B).

## Build

All you need is Docker. The build runs in a container, see `docker/Dockerfile`.
It installs only packages from a pinned package set in a local package folder,
so the same set gives the same image (see [docs/package-mirror.md](docs/package-mirror.md)).

```bash
./fetch-packages
./build
```

`./fetch-packages` (online) downloads the packages of the latest Tumbleweed
snapshot into `tw-<snapshot>/` in the package folder, and points the build's
repository file `mkosi.sandbox/etc/zypp/repos.d/mkosi.repo` to it;
`--snapshot=YYYYMMDD` picks another snapshot. `./build` then runs offline and checks
the package set against its `lock` first. The package folder is `mirror/` in the
project (not in git), or `MCOS_MIRROR_DIR=/some/dir` for both scripts.

The ISO ends up in `mkosi.output/mcos-<version>.iso`. The version is
`ImageVersion=` in `mkosi.conf`.

- `./build --image-version=1.0.0` builds another version.
- `./build --refresh` first rebuilds the container image (pinned in `docker/Dockerfile`: base image digest and `SNAPSHOT=`).
- `./build --shell` opens a shell in the build container.

Other options are passed on to mkosi. Internet access is needed only to build the
container image (`--refresh`) and for `./fetch-packages`.

### Signing key

`/usr` is signed with `mkosi.key` / `mkosi.crt`. `./build` generates them on the
first run. They are not in git, so keep a backup and use the same key for all
releases.

## Install

Boot the ISO on a UEFI machine with Secure Boot off (Hyper-V: Generation 2 VM). The
installer asks for keyboard layout, language, timezone and target disk, and erases
that disk. The first boot asks for an administrator user, network and NTP server.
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

## Layout

| Path | Content |
| --- | --- |
| `build`, `docker/` | Container build |
| `fetch-packages`, `sources/` | Fetching the packages, their upstream repository and signing key |
| `mkosi.sandbox/` | Repository file of the build: which package set it uses |
| `docs/` | Design notes |
| `mkosi.conf`, `mkosi.*` | Image definition and build scripts |
| `mkosi.repart/` | Partitions of the ISO |
| `mkosi.extra/` | Files added to the image: installer, first boot, `mcos-update`, partition layout and update definitions of the installed system |
| `bootmenu/` | Boot menu pieces of the ISO |
| `tests/` | Local KVM test drivers |

## Tests

The scripts in `tests/` run QEMU through `mkosi box`, so they need mkosi on the host
(`ToolsTree=yes` in `mkosi.conf` provides QEMU). Run them from the project directory.
