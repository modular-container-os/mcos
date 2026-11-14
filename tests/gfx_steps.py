#!/usr/bin/python3 -I
"""Boot the ISO and/or a disk with a graphical console and run steps.

Usage: tests/gfx_steps.py OUTDIR [--iso ISO] [--disk DISK] STEP...
Steps: wait:SECONDS  type:TEXT (+Enter)  key:QEMU-KEY  shot:NAME (OUTDIR/NAME.ppm)
Example (first boot of an installed disk):
  tests/gfx_steps.py /tmp/t --disk disk.raw wait:35 type:node1 ... shot:final
"""
import argparse
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from qemu_common import Monitor, qemu_cmd, start, stop  # noqa: E402

p = argparse.ArgumentParser()
p.add_argument("outdir")
p.add_argument("--iso")
p.add_argument("--disk")
p.add_argument("steps", nargs="*")
a = p.parse_args()

os.makedirs(a.outdir, exist_ok=True)
mon_path = os.path.join(a.outdir, "mon.sock")
if os.path.exists(mon_path):
    os.unlink(mon_path)

proc = start(qemu_cmd(a.outdir, mon_path, iso=a.iso, disk=a.disk, extra=["-vga", "std", "-display", "none"]))
mon = Monitor(mon_path)
try:
    for step in a.steps:
        kind, _, arg = step.partition(":")
        if kind == "wait":
            time.sleep(float(arg))
        elif kind == "type":
            mon.type(arg)
        elif kind == "key":
            mon.cmd(f"sendkey {arg}")
        elif kind == "shot":
            mon.screenshot(os.path.join(os.path.abspath(a.outdir), f"{arg}.ppm"))
        print(step, flush=True)
finally:
    stop(proc)
