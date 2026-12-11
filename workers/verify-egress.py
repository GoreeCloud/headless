#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Disposable local network enforcement qualification. Never contacts public IPs."""
import argparse
import ctypes
import errno
import json
import os
import platform
import re
import stat
import tempfile
import threading
import socket
import subprocess
import sys
import uuid
from pathlib import Path

# Reviewed x86_64 Linux UAPI numbers, not guessed on other architectures.
CREATE, ADD, RESTRICT = 444, 445, 446
BIND, CONNECT = 1, 2
RULE_PORT = 2
PR_SET_NO_NEW_PRIVS = 38

class Rules(ctypes.Structure):
    _fields_ = [("fs", ctypes.c_uint64), ("net", ctypes.c_uint64)]

class Port(ctypes.Structure):
    _fields_ = [("access", ctypes.c_uint64), ("port", ctypes.c_uint64)]

def namespace_check(parent):
    if sys.platform != "linux" or platform.machine() != "x86_64":
        raise RuntimeError("requires Linux x86_64")
    if os.readlink("/proc/self/ns/net") == parent:
        raise RuntimeError("network namespace not isolated")
    if set(os.listdir("/sys/class/net")) != {"lo"}:
        raise RuntimeError("non-loopback interface present")

def listener(ip):
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.settimeout(0.6)
    s.bind((ip, 0))
    s.listen(4)
    return s

def exchange(s):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as c:
        c.settimeout(0.6)
        try:
            c.connect(s.getsockname())
            with s.accept()[0] as peer:
                peer.settimeout(0.6)
                c.sendall(b"gc")
                if peer.recv(2) != b"gc":
                    return "unexpected"
                peer.sendall(b"ok")
                return "allowed" if c.recv(2) == b"ok" else "unexpected"
        except OSError as e:
            if e.errno in (errno.EACCES, errno.EPERM):
                return "denied_permission"
            if isinstance(e, TimeoutError):
                return "denied_timeout"
            return "error_" + str(e.errno)

def explicit_bind():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        try:
            s.bind(("127.0.0.1", 0))
            return "allowed"
        except OSError as e:
            return "denied_permission" if e.errno in (errno.EACCES, errno.EPERM) else "error_" + str(e.errno)

def landlock(port):
    lib = ctypes.CDLL(None, use_errno=True)
    lib.syscall.restype = ctypes.c_long
    abi = lib.syscall(CREATE, 0, 0, 1)
    if abi < 4:
        raise RuntimeError("Landlock TCP ABI unavailable")
    attr = Rules(0, BIND | CONNECT)
    fd = lib.syscall(CREATE, ctypes.byref(attr), ctypes.sizeof(attr), 0)
    if fd < 0:
        raise OSError(ctypes.get_errno(), "create Landlock ruleset")
    try:
        rule = Port(CONNECT, port)
        if lib.syscall(ADD, fd, RULE_PORT, ctypes.byref(rule), 0) != 0:
            raise OSError(ctypes.get_errno(), "add Landlock port rule")
        if lib.prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) != 0:
            raise OSError(ctypes.get_errno(), "no_new_privs")
        if lib.syscall(RESTRICT, fd, 0) != 0:
            raise OSError(ctypes.get_errno(), "restrict Landlock self")
        return abi
    finally:
        os.close(fd)

FAMILY_KEYS = ("unix_stream", "ipv4_tcp", "ipv4_udp", "ipv6_tcp", "ipv6_udp")
FAMILY_BASELINE = dict.fromkeys(FAMILY_KEYS, "allowed")
FAMILY_DENIAL = dict.fromkeys(FAMILY_KEYS, "denied_family")
FAMILY_DENIAL["unix_stream"] = "allowed"

def socket_families():
    # Socket creation only: no public address, DNS, listener or IPC peer.
    cases = ((socket.AF_UNIX, socket.SOCK_STREAM),
             (socket.AF_INET, socket.SOCK_STREAM),
             (socket.AF_INET, socket.SOCK_DGRAM),
             (socket.AF_INET6, socket.SOCK_STREAM),
             (socket.AF_INET6, socket.SOCK_DGRAM))
    result = {}
    for name, (family, kind) in zip(FAMILY_KEYS, cases):
        try:
            with socket.socket(family, kind):
                result[name] = "allowed"
        except OSError as e:
            # systemd's address-family filter specifically returns EAFNOSUPPORT.
            # An unsupported baseline or other errno is never denial evidence.
            result[name] = ("denied_family" if e.errno == errno.EAFNOSUPPORT
                            else "error_" + str(e.errno))
    return result

def family_probe():
    direct = socket_families()
    r, w = os.pipe()
    pid = os.fork()
    if pid == 0:
        os.close(r)
        try:
            os.write(w, json.dumps(socket_families()).encode("ascii"))
        finally:
            os.close(w)
            os._exit(0)
    os.close(w)
    try:
        inherited = os.read(r, 2048)
    finally:
        os.close(r)
        _, status = os.waitpid(pid, 0)
    if status != 0:
        raise RuntimeError("family inheritance probe failed")
    return {"direct": direct, "child": json.loads(inherited, object_pairs_hook=unique_receipt)}

# Linux v6.12+ UAPI scoped field (ABI 6), abstract Unix socket bit 0.
# https://kernel.org/doc/html/v6.12/userspace-api/landlock.html
class ScopeRules(ctypes.Structure):
    _fields_ = [("fs", ctypes.c_uint64), ("net", ctypes.c_uint64),
                ("scoped", ctypes.c_uint64)]


def abstract_scope():
    lib = ctypes.CDLL(None, use_errno=True)
    lib.syscall.restype = ctypes.c_long
    abi = lib.syscall(CREATE, 0, 0, 1)
    if abi < 6:
        raise RuntimeError("Landlock IPC scope unavailable")
    attr = ScopeRules(0, 0, 1)
    fd = lib.syscall(CREATE, ctypes.byref(attr), ctypes.sizeof(attr), 0)
    if fd < 0:
        raise OSError(ctypes.get_errno(), "create IPC ruleset")
    try:
        if lib.prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) != 0:
            raise OSError(ctypes.get_errno(), "no_new_privs")
        if lib.syscall(RESTRICT, fd, 0) != 0:
            raise OSError(ctypes.get_errno(), "restrict IPC scope")
        return abi
    finally:
        os.close(fd)


def abstract_listener():
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    try:
        s.settimeout(0.6)
        s.bind("\0gc-headless-probe-" + uuid.uuid4().hex)
        s.listen(4)
        return s
    except BaseException:
        s.close()
        raise


def abstract_exchange(s):
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as c:
        c.settimeout(0.6)
        try:
            c.connect(s.getsockname())
        except OSError as e:
            return ("denied_permission" if e.errno in (errno.EACCES, errno.EPERM)
                    else "error_" + str(e.errno))
        with s.accept()[0] as peer:
            peer.settimeout(0.6)
            c.sendall(b"gc")
            return "allowed" if peer.recv(2) == b"gc" else "unexpected"


def ipc_probe():
    # Both endpoints are disposable, random and in the verified private
    # network namespace. Never inspect or contact an existing host socket.
    with abstract_listener() as outside:
        baseline = abstract_exchange(outside)
        if baseline != "allowed":
            raise RuntimeError("IPC baseline failed")
        abi = abstract_scope()
        denied = abstract_exchange(outside)
        with abstract_listener() as inside:
            allowed = abstract_exchange(inside)
            r, w = os.pipe()
            pid = os.fork()
            if pid == 0:
                os.close(r)
                try:
                    payload = {"outside": abstract_exchange(outside),
                               "inside": abstract_exchange(inside)}
                    os.write(w, json.dumps(payload).encode("ascii"))
                finally:
                    os.close(w)
                    os._exit(0)
            os.close(w)
            try:
                raw = os.read(r, 512)
            finally:
                os.close(r)
                _, status = os.waitpid(pid, 0)
            if status != 0:
                raise RuntimeError("IPC child probe failed")
            return {"abi": abi, "baseline": baseline, "outside": denied,
                    "inside": allowed, "child": json.loads(raw, object_pairs_hook=unique_receipt)}


def descriptor_snapshot():
    # Single-threaded startup observation. listdir closes its own directory
    # descriptor before fstat; only that disappeared entry may be ignored.
    names = os.listdir("/proc/self/fd")
    if len(names) > 128 or any(not re.fullmatch(r"[0-9]{1,10}", n) for n in names):
        raise ValueError("descriptor inventory exceeds bound or is malformed")
    descriptors = {}
    disappeared = 0
    for n in names:
        fd = int(n)
        try:
            st = os.fstat(fd)
        except OSError as e:
            if e.errno != errno.EBADF or fd < 3:
                raise
            disappeared += 1
            continue
        descriptors[fd] = (st.st_mode, st.st_dev, st.st_ino, st.st_rdev)
    if disappeared != 1 or not {0, 1, 2} <= descriptors.keys():
        raise ValueError("descriptor enumeration not stable")
    return descriptors


def descriptor_admission():
    # No targets, descriptor numbers or private data are emitted. Refuse
    # extra handles, including harmless files; stdio may only be a pipe or
    # the Linux null character device, not a connected socket or file.
    try:
        first = descriptor_snapshot()
        if descriptor_snapshot() != first:
            raise ValueError("descriptor table changed")
        def safe_stdio(row):
            mode, _, _, rdev = row
            return stat.S_ISFIFO(mode) or (stat.S_ISCHR(mode) and rdev == os.makedev(1, 3))
        return ("admitted" if set(first) == {0, 1, 2}
                and all(safe_stdio(first[i]) for i in range(3)) else "refused")
    except (OSError, ValueError):
        return "indeterminate"


def descriptor_probe(parent):
    def probe(extra=(), stdio=subprocess.DEVNULL):
        process = subprocess.run(
            ["/usr/bin/python3", "-I", "-B", str(Path(__file__).resolve()),
             "--descriptor-child", parent],
            stdin=stdio, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
            close_fds=True, pass_fds=extra, timeout=3, check=True)
        receipt = json.loads(process.stdout, object_pairs_hook=unique_receipt)
        if type(receipt) is not dict or set(receipt) != {"admission"}:
            raise ValueError("invalid descriptor receipt")
        return receipt["admission"]
    direct = descriptor_admission()
    # Only synthetic owned handles. Never contact or use an existing peer.
    # A real socketpair is inherited in the negative controls, but the
    # receiver only inspects metadata; no data is exchanged on the socket.
    a, b = socket.socketpair()
    with a, b:
        clean = probe()
        extra = probe((a.fileno(),))
        redirected = probe(stdio=a)
        with tempfile.TemporaryFile() as file:
            regular = probe((file.fileno(),))
    return {"direct": direct, "clean_exec": clean, "extra_socket": extra,
            "socket_stdio": redirected, "extra_file": regular}


DESCRIPTOR_EXPECTED = {"direct": "admitted", "clean_exec": "admitted",
                       "extra_socket": "refused", "socket_stdio": "refused",
                       "extra_file": "refused"}


def child(mode, parent):
    namespace_check(parent)
    if mode == "descriptors":
        return descriptor_probe(parent)
    if mode == "ipc":
        return ipc_probe()
    if mode in ("family-baseline", "family"):
        return family_probe()
    with listener("127.0.0.1") as a, listener("127.0.0.2") as b:
        if mode != "port":
            return {"allowed_address": exchange(a), "denied_address": exchange(b)}
        # Prove both endpoints worked before applying the irreversible rule.
        before = [exchange(a), exchange(b)]
        if before != ["allowed", "allowed"]:
            raise RuntimeError("port probe baseline failed")
        if a.getsockname()[1] == b.getsockname()[1]:
            raise RuntimeError("distinct port baseline required")
        abi = landlock(a.getsockname()[1])
        after = [exchange(a), exchange(b)]
        bind = explicit_bind()
        # A fork inherits the restriction; no privilege change or external process.
        r, w = os.pipe()
        pid = os.fork()
        if pid == 0:
            os.close(r)
            try:
                os.write(w, exchange(b).encode("ascii"))
            finally:
                os.close(w)
                os._exit(0)
        os.close(w)
        try:
            inherited = os.read(r, 128).decode("ascii")
        finally:
            os.close(r)
            _, status = os.waitpid(pid, 0)
        if status != 0:
            raise RuntimeError("inheritance probe failed")
        return {"abi": abi, "baseline": before, "allowed_port": after[0],
                "denied_port": after[1], "bind": bind, "child_denied_port": inherited}

def path_root(value):
    root = Path(value)
    if not re.fullmatch(r"/tmp/gc-headless-path-[a-z0-9_]{8}", str(root)):
        raise ValueError("invalid disposable socket fixture path")
    st = root.lstat()
    if not stat.S_ISDIR(st.st_mode) or st.st_uid != os.geteuid() or stat.S_IMODE(st.st_mode) != 0o700:
        raise ValueError("unsafe fixture root")
    return root


def path_exchange(target):
    # Only predetermined synthetic paths under the newly created fixture.
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as c:
        c.settimeout(0.6)
        try:
            c.connect(str(target))
        except OSError as e:
            return ("denied_path" if e.errno in (errno.EACCES, errno.EPERM, errno.ENOENT)
                    else "error_" + str(e.errno))
        c.sendall(b"gc")
        return "allowed" if c.recv(2) == b"ok" else "unexpected"


def path_child(parent, parent_mount, root):
    namespace_check(parent)
    root = path_root(root)
    if not re.fullmatch(r"mnt:\[\d+\]", parent_mount):
        raise ValueError("invalid parent mount namespace")
    result = {}
    for name in ("permitted", "masked"):
        result[name] = path_exchange(root / name / "peer")
    result["mount_namespace_distinct"] = os.readlink("/proc/self/ns/mnt") != parent_mount
    return result


MASKED_PATH_EXPECTED = {"permitted": "allowed", "masked": "denied_path",
                        "mount_namespace_distinct": True}


def ipc_qualified(ipc):
    return (isinstance(ipc, dict)
            and set(ipc) == {"abi", "baseline", "outside", "inside", "child"}
            and type(ipc.get("abi")) is int and ipc["abi"] >= 6
            and ipc.get("baseline") == "allowed"
            and ipc.get("outside") == "denied_permission"
            and ipc.get("inside") == "allowed"
            and ipc.get("child") == {"outside": "denied_permission", "inside": "allowed"})


def combined_child(parent, parent_mount, root):
    namespace_check(parent)
    if descriptor_admission() != "admitted":
        return {"error": "startup_descriptor_refused"}
    status = Path("/proc/self/status").read_text()
    if not re.search(r"^NoNewPrivs:\s+1$", status, re.M):
        return {"error": "no_new_privileges_absent"}
    before = path_child(parent, parent_mount, root)
    if before != MASKED_PATH_EXPECTED or before.get("mount_namespace_distinct") is not True:
        return {"error": "pathname_mask_refused"}
    # Landlock scoping is irreversible. Test this in the same process as
    # mount masking and family filtering, not a separate permissive unit.
    ipc = ipc_probe()
    after = path_child(parent, parent_mount, root)
    family = family_probe()
    return {"startup": "admitted", "no_new_privileges": True, "before": before,
            "ipc": ipc, "after": after, "family": family,
            "final": descriptor_admission()}


def combined_qualified(value):
    if not isinstance(value, dict) or set(value) != {
            "startup", "no_new_privileges", "before", "ipc", "after", "family", "final"}:
        return False
    return (value["startup"] == "admitted" and value["final"] == "admitted"
            and value["no_new_privileges"] is True
            and all(isinstance(value[k], dict)
                    and value[k].get("mount_namespace_distinct") is True
                    and value[k] == MASKED_PATH_EXPECTED for k in ("before", "after"))
            and ipc_qualified(value["ipc"])
            and value["family"] == {"direct": FAMILY_DENIAL, "child": FAMILY_DENIAL})


def path_server(listener, stop, errors):
    listener.settimeout(0.2)
    while not stop.is_set():
        try:
            peer, _ = listener.accept()
        except TimeoutError:
            continue
        except OSError:
            errors.append("listener_error")
            return
        try:
            with peer:
                peer.settimeout(0.6)
                if peer.recv(2) != b"gc":
                    errors.append("unexpected_payload")
                    continue
                peer.sendall(b"ok")
        except OSError:
            errors.append("exchange_error")


def path_probe(parent):
    # Host-side peers are exclusively created here. They are synthetic and
    # never proxy, enumerate or contact any pre-existing host service.
    try:
        with tempfile.TemporaryDirectory(prefix="gc-headless-path-", dir="/tmp") as tmp:
            root = path_root(tmp)
            stop = threading.Event()
            errors = []
            sockets = []
            threads = []
            try:
                for name in ("permitted", "masked"):
                    folder = root / name
                    folder.mkdir(mode=0o700)
                    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                    sockets.append(listener)
                    listener.bind(str(folder / "peer"))
                    listener.listen(4)
                    thread = threading.Thread(target=path_server, args=(listener, stop, errors), daemon=True)
                    thread.start()
                    threads.append(thread)
                baseline = run_unit("path-baseline", parent, root)
                masked = run_unit("path-mask", parent, root)
                combined = run_unit("combined-offline", parent, root)
                # Independent positive control after mask: the endpoint
                # must still be live in the original mount namespace.
                post = {name: path_exchange(root / name / "peer")
                        for name in ("permitted", "masked")}
            finally:
                stop.set()
                for thread in threads:
                    thread.join(timeout=2)
                for listener in sockets:
                    listener.close()
            if errors or any(t.is_alive() for t in threads):
                return {"error": "fixture_listener_unconfirmed"}
            return {"baseline": baseline, "masked": masked, "post": post, "combined": combined}
    except (OSError, ValueError):
        return {"error": "pathname_fixture_unavailable"}


def path_qualified(value):
    if not isinstance(value, dict) or set(value) != {"baseline", "masked", "post"}:
        return False
    baseline = value["baseline"]
    return (isinstance(baseline, dict)
            and set(baseline) == {"permitted", "masked", "mount_namespace_distinct"}
            and baseline["permitted"] == "allowed" and baseline["masked"] == "allowed"
            and type(baseline["mount_namespace_distinct"]) is bool
            and isinstance(value["masked"], dict)
            and value["masked"].get("mount_namespace_distinct") is True
            and value["masked"] == {"permitted": "allowed", "masked": "denied_path",
                                    "mount_namespace_distinct": True}
            and value["post"] == {"permitted": "allowed", "masked": "allowed"})


def run_unit(mode, parent, root=None):
    unit = "gc-headless-egress-" + uuid.uuid4().hex + ".service"
    cmd = ["/usr/bin/systemd-run", "--user", "--wait", "--pipe", "--collect", "--quiet",
           "--unit=" + unit,
           "--property=PrivateNetwork=yes", "--property=NoNewPrivileges=yes",
           "--property=RuntimeMaxSec=15s", "--property=MemoryMax=128M",
           "--property=TasksMax=16", "--property=KillMode=control-group"]
    if mode == "address":
        cmd += ["--property=IPAddressDeny=any", "--property=IPAddressAllow=127.0.0.1/32"]
    if mode in ("family", "descriptors"):
        cmd += ["--property=RestrictAddressFamilies=AF_UNIX"]
    if mode in ("path-baseline", "path-mask", "combined-offline"):
        root = path_root(str(root))
        cmd += ["--property=RestrictAddressFamilies=AF_UNIX"]
        if mode in ("path-mask", "combined-offline"):
            cmd += ["--property=InaccessiblePaths=" + str(root / "masked")]
        flag = "--combined-child" if mode == "combined-offline" else "--path-child"
        cmd += ["/usr/bin/python3", "-I", "-B", str(Path(__file__).resolve()), flag,
                parent, os.readlink("/proc/self/ns/mnt"), str(root)]
    else:
        cmd += ["/usr/bin/python3", str(Path(__file__).resolve()), "--child", mode, parent]
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=25)
        if p.returncode != 0:
            return {"error": "unit_or_probe_failed", "exit": p.returncode}
        return json.loads(p.stdout, object_pairs_hook=unique_receipt)
    except (OSError, subprocess.TimeoutExpired, ValueError):
        return {"error": "unit_or_probe_unavailable"}
    finally:
        # Never stop unrelated services. RuntimeMaxSec independently bounds the probe.
        try:
            subprocess.run(["/usr/bin/systemctl", "--user", "stop", unit],
                           capture_output=True, timeout=5)
        except (OSError, subprocess.TimeoutExpired):
            pass

def qualify():
    parent = os.readlink("/proc/self/ns/net")
    baseline = run_unit("baseline", parent)
    address = run_unit("address", parent)
    port = run_unit("port", parent)
    family_baseline = run_unit("family-baseline", parent)
    family = run_unit("family", parent)
    ipc = run_unit("ipc", parent)
    paths = path_probe(parent)
    combined = paths.pop("combined", None)
    descriptors = run_unit("descriptors", parent)
    return assess(baseline, address, port, family_baseline, family, ipc, paths, descriptors, combined)

def unique_receipt(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate receipt field")
        result[key] = value
    return result

def assess(baseline, address, port, family_baseline=None, family=None, ipc=None, paths=None, descriptors=None, combined=None):
    # Invalid or ambiguous receipts are not evidence. Preserve a bounded
    # reason instead of raising on unexpected JSON types.
    if not isinstance(baseline, dict):
        baseline = {"error": "malformed_receipt"}
    if not isinstance(address, dict):
        address = {"error": "malformed_receipt"}
    if not isinstance(port, dict):
        port = {"error": "malformed_receipt"}
    baseline_ok = baseline == {"allowed_address": "allowed", "denied_address": "allowed"}
    # A timeout can be packet filtering, but only when a working baseline and
    # a successful permitted connection were observed. Never accept connection
    # refused, unsupported unit, missing receipt or arbitrary errors as denial.
    address_ok = (baseline_ok and set(address) == {"allowed_address", "denied_address"}
                  and address.get("allowed_address") == "allowed"
                  and address.get("denied_address") in ("denied_permission", "denied_timeout"))
    port_ok = (set(port) == {"abi", "baseline", "allowed_port", "denied_port",
                             "bind", "child_denied_port"}
               and type(port.get("abi")) is int and port["abi"] >= 4
               and port.get("baseline") == ["allowed", "allowed"]
               and port.get("allowed_port") == "allowed"
               and all(port.get(k) == "denied_permission"
                       for k in ("denied_port", "bind", "child_denied_port")))
    if not isinstance(family_baseline, dict):
        family_baseline = {"error": "malformed_receipt"}
    if not isinstance(family, dict):
        family = {"error": "malformed_receipt"}
    family_ok = (family_baseline == {"direct": FAMILY_BASELINE, "child": FAMILY_BASELINE}
                 and family == {"direct": FAMILY_DENIAL, "child": FAMILY_DENIAL})
    if not isinstance(ipc, dict):
        ipc = {"error": "malformed_receipt"}
    ipc_ok = ipc_qualified(ipc)
    paths_ok = path_qualified(paths)
    if not isinstance(paths, dict):
        paths = {"error": "malformed_receipt"}
    descriptors_ok = type(descriptors) is dict and descriptors == DESCRIPTOR_EXPECTED
    if not isinstance(descriptors, dict):
        descriptors = {"error": "malformed_receipt"}
    combined_ok = family_ok and ipc_ok and paths_ok and descriptors_ok and combined_qualified(combined)
    if not isinstance(combined, dict):
        combined = {"error": "malformed_receipt"}
    # Separate units and the synthetic combined control prove only local observations, not a combined
    # production broker, inherited socket confinement, IPC or resolver custody.
    return {"scope": "isolated-loopback-qualification", "baseline": baseline,
            "address_filter": address, "tcp_port_filter": port,
            "address_filter_qualified": address_ok, "tcp_port_filter_qualified": port_ok,
            "socket_family_baseline": family_baseline, "socket_family_filter": family,
            "socket_family_filter_qualified": family_ok,
            "abstract_ipc_scope": ipc, "abstract_ipc_scope_qualified": ipc_ok,
            "pathname_ipc_scope": paths, "pathname_ipc_scope_qualified": paths_ok,
            "descriptor_admission": descriptors, "descriptor_admission_qualified": descriptors_ok,
            "combined_offline_control": combined,
            "combined_offline_control_qualified": combined_ok,
            "chromium_worker_qualified": False,
            "production_egress_qualified": False, "network_enabled": False,
            "status": "local_probes_passed" if address_ok and port_ok and family_ok and ipc_ok and paths_ok and descriptors_ok and combined_ok else "blocked"}

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--child", nargs=2, metavar=("MODE", "PARENT_NET"), help=argparse.SUPPRESS)
    p.add_argument("--path-child", nargs=3, help=argparse.SUPPRESS)
    p.add_argument("--descriptor-child", help=argparse.SUPPRESS)
    p.add_argument("--combined-child", nargs=3, help=argparse.SUPPRESS)
    args = p.parse_args()
    if sum(bool(x) for x in (args.child, args.path_child, args.descriptor_child, args.combined_child)) > 1:
        raise ValueError("conflicting probe modes")
    if args.combined_child:
        print(json.dumps(combined_child(*args.combined_child)))
        return 0
    if args.descriptor_child:
        namespace_check(args.descriptor_child)
        print(json.dumps({"admission": descriptor_admission()}))
        return 0
    if args.path_child:
        print(json.dumps(path_child(*args.path_child)))
        return 0
    if args.child:
        mode, parent = args.child
        if mode not in {"baseline", "address", "port", "family-baseline", "family", "ipc", "descriptors"}:
            raise RuntimeError("invalid probe")
        print(json.dumps(child(mode, parent)))
        return 0
    result = qualify()
    print(json.dumps(result, indent=2))
    return 0 if result["status"] == "local_probes_passed" else 2

if __name__ == "__main__":
    sys.exit(main())
