"""Shared helpers for the local KVM tests (run from the project directory).

QEMU runs from the mkosi tools tree (`mkosi box`), with OVMF (Secure Boot off)
like a Hyper-V Gen 2 VM. Screenshots go through the QEMU monitor.
"""
import os
import shutil
import socket
import subprocess
import time

OVMF_CODE = "/usr/share/qemu/ovmf-x86_64-4m-code.bin"
OVMF_VARS = "mkosi.tools/usr/share/qemu/ovmf-x86_64-4m-vars.bin"


def qemu_cmd(workdir: str, monitor: str, iso: str | None = None, disk: str | None = None,
             extra: list[str] = ()) -> list[str]:
    # Firmware variables persist per work dir, like a VM's NVRAM.
    vars_fd = os.path.join(workdir, "vars.fd")
    if not os.path.exists(vars_fd):
        shutil.copy(OVMF_VARS, vars_fd)
    cmd = [
        "mkosi", "box", "--",
        "qemu-system-x86_64", "-machine", "q35,smm=off", "-enable-kvm", "-cpu", "host",
        "-smp", "2", "-m", "2048",
        "-drive", f"if=pflash,format=raw,readonly=on,file={OVMF_CODE}",
        "-drive", f"if=pflash,format=raw,file={vars_fd}",
        "-device", "virtio-scsi-pci,id=scsi",
        "-nic", "user,model=virtio-net-pci",
        "-monitor", f"unix:{monitor},server,nowait",
    ]
    if iso:
        cmd += ["-drive", f"if=none,id=cd,file={iso},media=cdrom,readonly=on",
                "-device", "scsi-cd,drive=cd,bootindex=1"]
    if disk:
        cmd += ["-drive", f"if=none,id=hd,file={disk},format=raw",
                "-device", "scsi-hd,drive=hd,bootindex=2"]
    return cmd + list(extra)


class Monitor:
    def __init__(self, path: str):
        self.sock = socket.socket(socket.AF_UNIX)
        for _ in range(60):
            try:
                self.sock.connect(path)
                break
            except OSError:
                time.sleep(1)
        self.sock.recv(4096)

    def cmd(self, c: str) -> None:
        self.sock.sendall(c.encode() + b"\n")
        time.sleep(0.05)

    def screenshot(self, path: str) -> None:
        self.cmd(f"screendump {path}")
        time.sleep(1)

    KEYS = {" ": "spc", "-": "minus", ".": "dot", "/": "slash", ";": "semicolon",
            "|": "shift-backslash", "^": "shift-6", "@": "shift-2", "_": "shift-minus",
            "'": "apostrophe", "=": "equal", ">": "shift-dot", "&": "shift-7"}

    def type(self, text: str, enter: bool = True) -> None:
        for ch in text:
            if ch.isupper():
                self.cmd(f"sendkey shift-{ch.lower()}")
            else:
                self.cmd(f"sendkey {self.KEYS.get(ch, ch)}")
        if enter:
            self.cmd("sendkey ret")


def start(cmd: list[str], **kw) -> subprocess.Popen:
    # Own process group: `mkosi box` forks QEMU, and stop() must take both down.
    return subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, start_new_session=True, **kw)


def stop(proc: subprocess.Popen) -> None:
    try:
        os.killpg(proc.pid, 9)
    except ProcessLookupError:
        pass
    proc.wait()
