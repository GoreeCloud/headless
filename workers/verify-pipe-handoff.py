#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Test-only one-way text receipt. No network or broker request interface."""
import ctypes
import errno
import hashlib
import importlib.util
import json
import os
import platform
import socket
import sys
from pathlib import Path

MAX_BYTES = 64 << 10

def bounded_text(stream):
    raw = stream.read(MAX_BYTES + 1)
    if len(raw) > MAX_BYTES:
        raise ValueError("payload limit")
    raw.decode("utf-8", errors="strict")
    return raw

def denied(call):
    try:
        with call():
            return False
    except OSError as exc:
        return exc.errno == errno.EPERM

def socketpair_denied():
    try:
        a, b = socket.socketpair()
        a.close()
        b.close()
        return False
    except OSError as exc:
        return exc.errno == errno.EPERM

def socket_denials():
    return all(denied(lambda: socket.socket(family, kind))
               for family, kind in (
                   (socket.AF_INET, socket.SOCK_STREAM),
                   (socket.AF_INET, socket.SOCK_DGRAM),
                   (socket.AF_INET6, socket.SOCK_STREAM),
                   (socket.AF_INET6, socket.SOCK_DGRAM),
                   (socket.AF_UNIX, socket.SOCK_STREAM),
                   (socket.AF_UNIX, socket.SOCK_DGRAM))) and socketpair_denied()

def uring_refused():
    # x86_64 Linux UAPI io_uring_setup, null parameters. Do not create a ring.
    if platform.machine() != "x86_64":
        return False
    libc = ctypes.CDLL(None, use_errno=True)
    libc.syscall.restype = ctypes.c_long
    ctypes.set_errno(0)
    return libc.syscall(425, 1, 0) == -1 and ctypes.get_errno() == errno.EPERM

def main():
    if len(sys.argv) != 2:
        return 2
    spec = importlib.util.spec_from_file_location("egress", Path(__file__).with_name("verify-egress.py"))
    egress = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(egress)
    egress.namespace_check(sys.argv[1])
    status = dict(line.split(":", 1) for line in Path("/proc/self/status").read_text().splitlines() if ":" in line)
    if (status.get("NoNewPrivs", "").strip() != "1"
            or status.get("Seccomp", "").strip() != "2"
            or egress.descriptor_admission() != "admitted"
            or not socket_denials() or not uring_refused()):
        return 2
    try:
        raw = bounded_text(sys.stdin.buffer)
    except (ValueError, UnicodeError):
        return 2
    if egress.descriptor_admission() != "admitted" or not socket_denials():
        return 2
    print(json.dumps({"scope": "synthetic-pipe-handoff", "bytes": len(raw),
                      "sha256": hashlib.sha256(raw).hexdigest(),
                      "socket_creation_denied": True, "uring_setup_refused": True,
                      "production_egress_qualified": False, "network_enabled": False},
                     separators=(",", ":")))
    return 0

if __name__ == "__main__":
    sys.exit(main())
