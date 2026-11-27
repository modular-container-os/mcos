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

Boot the ISO on a UEFI machine with Secure Boot off (Hyper-V: Generation 2 VM;
Secure Boot support is on the [roadmap](docs/roadmap.md#9-secure-boot)). The
installer only asks for the target disk, and erases that disk: it lists the disks
(not the installer medium) with what is on them, and before erasing one it shows its
partitions and any Modular Container OS version installed there, with No as the
default answer. The first boot (`mcos-config firstboot`) asks, one page after the
other, for keyboard layout, language, timezone (each list searchable, with
descriptions), host name, network (the ethernet devices with what they got and
whether the gateway answers; per device DHCP or static IPv4, DNS, speed/duplex),
NTP server and an administrator user. root is locked; the administrator has passwordless
`sudo`. If the setup fails, the console gets a root shell, and the setup runs again
on the next boot until it has gone through to the end.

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
and `cryptsetup` (the base only has `libcryptsetup12`, which systemd needs for dm-verity). Kernel modules (`iscsi_tcp`, `nfs`, `dm_crypt`) stay in the base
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
| `docs/` | [Roadmap](docs/roadmap.md) and design notes |
| `mkosi.conf`, `mkosi.*` | Image definition and build scripts |
| `mkosi.repart/` | Partitions of the ISO |
| `mkosi.extra/` | Files added to the image: installer, first boot, `mcos-update`, partition layout and update definitions of the installed system |
| `tui/` | The text UIs in Go ([Bubble Tea](https://github.com/charmbracelet/bubbletea)): `mcos-tui`, the installer's disk selection and confirmation, and `mcos-config`, the first boot setup (later also the admin's configuration tool). Their modules come from the build folder |
| `bootmenu/` | Boot menu pieces of the ISO |
| `tests/` | Local KVM test drivers |

## Tests

The scripts in `tests/` run QEMU through `mkosi box`, so they need mkosi on the host
(`ToolsTree=yes` in `mkosi.conf` provides QEMU). Run them from the project directory.
They boot a q35 VM with OVMF (Secure Boot off) and KVM, the ISO as a SCSI CD and a
raw disk file (e.g. `truncate -s 16G disk.raw`); OUTDIR keeps the VM's firmware
variables, screenshots and logs.

| Driver | Use | Example |
| --- | --- | --- |
| `tests/gfx_steps.py` | Graphical console: type keys, take screenshots (installer, first boot) | `tests/gfx_steps.py t1 --iso mkosi.output/mcos-0.12.2.iso --disk disk.raw wait:30 key:ret wait:20 shot:installer` |
| `tests/serial_session.py` | Serial console of an installed disk (first boot done): log in, run commands, swap the ISO, reboot | `tests/serial_session.py t1 --disk disk.raw login:admin:secret iso:mkosi.output/mcos-0.12.2.iso "cmd:mcos-update --yes" "cmd:mcos-update --status"` |
| `tests/initrd_debug.py` | Boot ISO + disk via "Boot from hard disk" and run commands in the initrd debug shell | `tests/initrd_debug.py t1 mkosi.output/mcos-0.12.2.iso disk.raw "lsblk -o NAME,PARTLABEL"` |

The text UIs have unit tests (`cd tui && go test ./...`). Without touching the machine,
`go run ./cmd/mcos-tui select-disk --exclude /dev/sdb --lsblk-json
internal/disks/testdata/mixed.json` shows the installer with test disks, and `go run
./cmd/mcos-config firstboot --dry-run` goes through the first boot and prints the
changes it would have made (sample network devices where there is no nmcli).

The QEMU drivers are for manual runs, not yet an automated suite (see the
[roadmap](docs/roadmap.md#7-end-to-end-tests)).

## Roadmap

See [docs/roadmap.md](docs/roadmap.md): done so far, and next (end-to-end tests,
first release, system extensions, Secure Boot, network-based updates, further
architectures).
