#!/usr/bin/python3 -I
"""Boot an installed disk with a serial console and run steps on it; the VM
keeps running across reboots, and the CD drive can be changed meanwhile.

Usage: tests/serial_session.py OUTDIR --disk DISK [--iso ISO] STEP...
Steps:
  login:USER:PASSWORD  wait for the login prompt, log in, become root (sudo -i)
  cmd:COMMAND          run a command in the root shell, wait for the prompt
  send:TEXT            type a line without waiting (e.g. systemctl reboot)
  upload:LOCAL:REMOTE  copy a (small) local file to the VM, executable
  expect:TEXT[:SECS]   wait for TEXT on the console (default 300 s)
  iso:PATH             insert an ISO into the CD drive; iso: ejects it
  wait:SECONDS
Everything from the console is echoed to stdout and OUTDIR/serial.log.
The disk boots with console=ttyS0 (SMBIOS kernel-cmdline-extra), so its first
boot setup must already be done.
"""
import argparse
import base64
import os
import pty
import re
import select
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from qemu_common import Monitor, qemu_cmd, stop  # noqa: E402

PROMPT = "__P__# "
# Colors, cursor movement and OSC sequences (e.g. systemd's OSC 3008 context
# markers), stripped before matching
ESCAPES = re.compile(rb"\x1b\[[0-9;?=]*[A-Za-z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)")

p = argparse.ArgumentParser()
p.add_argument("outdir")
p.add_argument("--disk", required=True)
p.add_argument("--iso")
p.add_argument("steps", nargs="*")
a = p.parse_args()

os.makedirs(a.outdir, exist_ok=True)
mon_path = os.path.join(a.outdir, "mon.sock")
if os.path.exists(mon_path):
    os.unlink(mon_path)

master, slave = pty.openpty()
extra = ["-vga", "std", "-display", "none", "-serial", "stdio",
         "-smbios", "type=11,value=io.systemd.stub.kernel-cmdline-extra=console=ttyS0"]
cmd = qemu_cmd(a.outdir, mon_path, iso=a.iso, disk=a.disk, extra=extra)
if not a.iso:
    # Empty CD drive, so that an ISO can be inserted later
    cmd += ["-drive", "if=none,id=cd,media=cdrom,readonly=on", "-device", "scsi-cd,drive=cd,bootindex=1"]
proc = subprocess.Popen(cmd, stdin=slave, stdout=slave, stderr=slave, start_new_session=True)
os.close(slave)
log = open(os.path.join(a.outdir, "serial.log"), "wb")
buf = b""


def read_until(token: str, timeout: float) -> bool:
    global buf
    tok = token.encode()
    end = time.time() + timeout
    while True:
        if tok in buf:
            buf = buf[buf.index(tok) + len(tok):]
            return True
        if time.time() > end:
            return False
        r, _, _ = select.select([master], [], [], 1)
        if r:
            try:
                data = os.read(master, 65536)
            except OSError:
                return False
            log.write(data)
            log.flush()
            sys.stdout.write(data.decode(errors="replace"))
            sys.stdout.flush()
            buf = ESCAPES.sub(b"", buf + data)


def drain() -> None:
    """Forget pending console output (e.g. a prompt printed after the last step)."""
    global buf
    read_until("\0never\0", 1)
    buf = b""


def send(line: str) -> None:
    for i in range(0, len(line), 16):
        os.write(master, line[i:i + 16].encode())
        time.sleep(0.05)
    os.write(master, b"\r")


def fail(msg: str) -> None:
    print(f"\n*** {msg}", flush=True)
    raise SystemExit(1)


try:
    mon = Monitor(mon_path)
    for step in a.steps:
        kind, _, arg = step.partition(":")
        print(f"\n=== {step}", flush=True)
        if kind == "login":
            user, _, password = arg.partition(":")
            if not read_until("login: ", 600):
                fail("no login prompt")
            time.sleep(1)
            send(user)
            if not read_until("Password: ", 30):
                fail("no password prompt")
            send(password)
            time.sleep(2)
            send("sudo -i")
            time.sleep(2)
            # (split, so that the echoed command line doesn't match the prompt)
            send(f"PS1='{PROMPT[:3]}''{PROMPT[3:]}'; export SYSTEMD_PAGER=cat SYSTEMD_COLORS=0 TERM=dumb; stty cols 200")
            if not read_until(PROMPT, 30):
                fail("no root shell")
        elif kind == "cmd":
            drain()
            send(arg)
            if not read_until(PROMPT, 900):
                fail("command timed out")
        elif kind == "upload":
            local, _, remote = arg.partition(":")
            data = base64.encodebytes(open(local, "rb").read()).decode()
            send(f"base64 -d > {remote} <<'__EOF__'")
            for line in data.splitlines():
                send(line)
            drain()
            send(f"__EOF__\nchmod +x {remote}")
            if not read_until(PROMPT, 300):
                fail("upload timed out")
        elif kind == "send":
            send(arg)
        elif kind == "expect":
            text, _, secs = arg.rpartition(":")
            if not secs.isdigit():
                text, secs = arg, ""
            if not read_until(text, float(secs or 300)):
                fail(f"'{text}' not seen")
        elif kind == "iso":
            mon.cmd(f"change cd {arg}" if arg else "eject -f cd")
            time.sleep(2)
        elif kind == "wait":
            time.sleep(float(arg))
finally:
    stop(proc)
    log.close()
