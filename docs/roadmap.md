# Roadmap

Where Modular Container OS stands and what comes next. Design notes for single
steps are linked from their entries.

Steps 1, 2, 4 and 5 were reconstructed from the git history and the code; steps 3
and 6 are the numbers the design notes already used.

| Step | Topic | Status |
| --- | --- | --- |
| 1 | [Image-based OS build](#1-image-based-os-build) | done |
| 2 | [Installer and first boot](#2-installer-and-first-boot) | done |
| 2a | [mcos-config admin mode](#2a-mcos-config-admin-mode) | next |
| 3 | [Pinned packages: the build folder](#3-pinned-packages-the-build-folder) | done (Tumbleweed) |
| 4 | [A/B update and rollback](#4-ab-update-and-rollback) | done, not tested end to end |
| 5 | [Lean base OS](#5-lean-base-os) | done |
| 6 | [System extensions](#6-system-extensions) | planned |
| 7 | [End-to-end tests](#7-end-to-end-tests) | next |
| 8 | [First release](#8-first-release) | after step 7 |
| 9 | [Secure Boot](#9-secure-boot) | planned |
| 10 | [Network-based update](#10-network-based-update) | planned |
| 11 | [Further architectures](#11-further-architectures) | planned |
| 12 | [Leap / SLES](#12-leap--sles) | on hold |

## 1. Image-based OS build

mkosi builds the image from openSUSE Tumbleweed packages: systemd-boot, a
unified kernel image (UKI), a read-only squashfs `/usr` with a signed dm-verity
hash, and an ESP. The output is one ISO that boots as CD/DVD (El Torito) and as
a disk image. `mkosi.postoutput` fixes the ISO up for Hyper-V Gen 2 VMs (GPT
padding, ISO 9660 volume size).

## 2. Installer and first boot

- The ISO's boot menu offers "Install" (the UKI plus the `install.addon.efi`
  cmdline addon) and "Boot from hard disk" (`bootmenu/hdboot.c`).
- The installer (`mkosi.extra/usr/libexec/mcos/sysinstall`, around
  systemd-sysinstall) only asks for the target disk and erases it. The question is
  `mcos-tui select-disk` (`tui/`, Go with Bubble Tea): the disks with what is on
  them, and a confirmation that lists the disk's partitions and an installed MCOS
  version. If mcos-tui fails, the installer falls back to the old `dialog` question.
  The install itself runs in the background, shown by `mcos-tui progress`: the
  current step with a spinner, then a 10 second countdown to the reboot, or on
  failure the end of the log with Try again (back to the disk question), Reboot
  and Shell. mcos-tui only reads the log and the exit code; if it fails, the
  output is shown as text.
- The first boot of the installed system (`mcos-firstboot.service`) is
  `mcos-config firstboot` (`tui/cmd/mcos-config`, since 0.12.0; it replaced the
  `dialog` scripts `firstboot`, `console-setup` and `ntp-test`). Its pages
  (`tui/internal/config`): keyboard layout (applied at once), language (about 60
  Latin-script locales), timezone, host name, network (the ethernet devices get
  DHCP profiles when the page opens; each can be changed and applied on its
  own: on/off, DHCP or static IPv4 with the mask from a list, DNS,
  speed/duplex, and IPv6 off (default), auto (SLAAC), DHCPv6 or manual with the
  prefix from a list and its own DNS, through nmcli),
  NTP server (with an SNTP check) and the administrator user. root is locked;
  the administrator has passwordless `sudo`. The lists describe their entries:
  keymaps from xkeyboard-config's `base.lst` and languages in their own names
  (`/usr/share/mcos/*.tsv`, made by `mkosi.build.chroot`), time zones from
  tzdata's `zone.tab`.
- The service runs on the first boot and again until mcos-config has written
  `/var/lib/mcos/firstboot.done`; a failed setup leaves a root shell on the
  console. Systems set up before 0.12.0 are left alone.

## 2a. mcos-config admin mode

`sudo mcos-config` on the running system: a menu of the same pages
(`config.Page`), each loaded with the current settings and applied on its own.
To do: `Load` from the system (vconsole.conf, locale.conf, /etc/localtime, nmcli
profiles, timesyncd), a user page for adding users and SSH keys (the
`system.Admin.SSHKey` support is there, the first boot doesn't ask for it), and then `dialog` (still used by `mcos-update` and the
installer's fallback) can leave the image.

## 3. Pinned packages: the build folder

`./prepare.sh DIR` (online) stores a fixed package set and the builder image in a
build folder; `./build.sh DIR` (offline) builds only from it. See
[package-mirror.md](package-mirror.md).

## 4. A/B update and rollback

`mcos-update` writes the `/usr` of an attached installer medium into the free
slot with systemd-sysupdate and links its UKI with 3 boot tries. If the new
version has failed units, `mcos-boot-failed` reboots; after 3 failed tries
systemd-boot falls back to the previous version. `--status` and `--rollback`
manage the installed versions.

Open: an install and update test on KVM and Hyper-V (step 7).

## 5. Lean base OS

The base carries no workload-specific packages. The Longhorn dependencies
(`open-iscsi`, `nfs-client`, `cryptsetup`) left the base in 0.10.1; their kernel
modules stay in the base kernel. `cryptsetup` and `veritysetup` had also brought
`device-mapper`, whose udev rules create the `/dev/mapper/*` names, and
`libcryptsetup12`, which systemd loads at run time for dm-verity. Without them
the installer of 0.11.0 couldn't find its medium, and couldn't set up the new
`/usr` ("Failed to decrypt/set up image: Operation not supported"). Since 0.11.2
both are back (the library only; the `cryptsetup` CLI comes with the extension).

## 6. System extensions

Workloads come as systemd-sysext images on top of `/usr`: first Docker, and RKE2
with Longhorn (bringing `open-iscsi`, `nfs-client`, `cryptsetup`). Rules are in
the README ([Extensions](../README.md#extensions)):

- built from the same build folder as the base (add the extensions' packages to
  the fetch build of `./prepare.sh`, or a second fetch run), with a matching
  `extension-release` file;
- only `/usr` and `/opt`; what the packages expect in `/etc` and `/var` comes
  from their own `tmpfiles.d` entries;
- units shipped enabled; `daemon-reload`, `systemd-sysusers` and
  `systemd-tmpfiles --create` after merging.

Open: how extensions are built (mkosi sub-images or a separate config), signed,
delivered and updated together with the base version.

## 7. End-to-end tests

Turn the drivers in `tests/` into a scripted run on KVM:
install from the ISO → first boot setup → `mcos-update` to a second version →
failed-boot fallback → `mcos-update --rollback`. Then the same by hand on
Hyper-V (Gen 2, Secure Boot off), and later in CI (needs KVM on the runner).

## 8. First release

A git tag, plus next to the ISO a tarball of its build folder
(`tar -C <parent> -cf - <folder> | zstd > mcos-build-<id>.tar.zst`), which
already contains the builder image ([Git and
releases](package-mirror.md#git-and-releases)). Needs step 7 first.

## 9. Secure Boot

Today the ISO and the installed system need Secure Boot off. To do:

- sign the UKI, the installer addon, `hdboot.efi` and systemd-boot (mkosi
  `SecureBoot=`), with a key kept like the verity key;
- decide between shim (boots with the firmware's default Microsoft keys, e.g.
  Hyper-V's "Microsoft UEFI Certificate Authority" template) and enrolling own
  keys (`secure-boot-enroll` in systemd-boot);
- signed kernel modules; then drop "Secure Boot off" from the install
  instructions.

## 10. Network-based update

Today updates come only from an attached installer medium. Next to that:
systemd-sysupdate from an HTTP(S) source (`Type=url-file` transfers, a signed
`SHA256SUMS` manifest), a published update directory per release, and
`mcos-update` choosing between medium and network. Possibly a timer for
automatic updates, with the same boot-counting fallback.

## 11. Further architectures

Everything is x86_64 today. For aarch64 (and others):

- `bootmenu/hdboot.c` and its gnu-efi build in `mkosi.build.chroot`
  (`crt0-efi-x86_64.o`, `elf_x86_64_efi.lds`, `efi-app-x86_64`, `BOOTX64.EFI`);
- `addonx64.efi.stub` for the installer addon;
- the Hyper-V and PS/2 modules in `KernelInitrdModules=` (x86-only parts);
- OVMF paths in `tests/qemu_common.py`;
- a build folder and builder image per architecture.

## 12. Leap / SLES

On hold until they ship systemd >= 261, see
[package-mirror.md, section 6](package-mirror.md#6-leap--sles-out-for-now).
