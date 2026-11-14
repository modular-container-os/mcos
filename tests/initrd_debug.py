#!/usr/bin/python3 -I
"""Boot ISO + disk, pick "Boot from hard disk", and run commands in an initrd
debug shell on the serial port (rd.systemd.debug_shell, via SMBIOS cmdline).

Usage: tests/initrd_debug.py OUTDIR ISO DISK CMD...
"""
import os
import pty
import subprocess
import select
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from qemu_common import Monitor, qemu_cmd, stop  # noqa: E402

outdir, iso, disk = sys.argv[1:4]
commands = sys.argv[4:]
os.makedirs(outdir, exist_ok=True)
mon_path = os.path.join(outdir, "mon.sock")
if os.path.exists(mon_path):
    os.unlink(mon_path)

master, slave = pty.openpty()
extra = ["-vga", "std", "-display", "none", "-serial", "stdio",
         "-smbios", "type=11,value=io.systemd.stub.kernel-cmdline-extra=rd.systemd.debug_shell=ttyS0"]
# Like qemu_common.start(), but with the serial console on a pty
proc = subprocess.Popen(qemu_cmd(outdir, mon_path, iso=iso, disk=disk, extra=extra),
                        stdin=slave, stdout=slave, stderr=slave, start_new_session=True)
os.close(slave)
log = open(os.path.join(outdir, "serial.log"), "wb")
buf = b""


def read_until(token: bytes, timeout: float) -> bool:
    global buf
    end = time.time() + timeout
    while time.time() < end:
        r, _, _ = select.select([master], [], [], 1)
        if r:
            data = os.read(master, 65536)
            log.write(data)
            log.flush()
            buf += data
            if token in buf:
                buf = buf[buf.index(token) + len(token):]
                return True
    return False


def send(line: str) -> None:
    for i in range(0, len(line), 16):
        os.write(master, line[i:i + 16].encode())
        time.sleep(0.05)
    os.write(master, b"\r")


try:
    mon = Monitor(mon_path)
    time.sleep(4.5)
    mon.cmd("sendkey down")
    mon.cmd("sendkey ret")
    ok = False
    for _ in range(30):
        send("")
        if read_until(b":/ #", 5):
            ok = True
            break
    print("initrd shell:", ok, flush=True)
    if ok:
        send("PS1='__P__# '; export SYSTEMD_PAGER=cat TERM=dumb")
        read_until(b"__P__# ", 20)
        for c in commands:
            send(c)
            read_until(b"__P__# ", 120)
finally:
    stop(proc)
    log.close()
