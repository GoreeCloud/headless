#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Local IPv4 route-policy qualification in a disposable user/network namespace.

No host routes, firewall rules, public destinations, persistent namespaces,
or production privileges are modified.
"""
import errno
import json
import os
from pathlib import Path
import select
import socket
import subprocess
import sys
import threading

IP = "/usr/bin/ip"
SETPRIV = "/usr/bin/setpriv"
UNSHARE = "/usr/bin/unshare"
PYTHON = "/usr/bin/python3"
SELF = str(Path(__file__).resolve())
ENV = {"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
ALLOWED = "127.0.0.1"
DENIED = "127.0.0.2"
LIMIT = 1024
BASE = ["0:", "32766:", "32767:"]
FILTERED = ["10:", "20:", "32766:", "32767:"]

def command(args, timeout=3):
    return subprocess.run(args, capture_output=True, text=True, env=ENV,
                          stdin=subprocess.DEVNULL, close_fds=True, timeout=timeout)

def require(args):
    p = command(args)
    if p.returncode:
        raise RuntimeError("namespace command refused")
    return p.stdout

def ns(kind):
    return os.readlink("/proc/self/ns/" + kind)

def namespace_check(host_user, host_net):
    mapping = Path("/proc/self/uid_map").read_text().split()
    # Netlink is scoped to the current network namespace. A previously
    # mounted sysfs can still reflect the parent namespace.
    links = json.loads(require([IP, "-j", "link", "show"]))
    if (os.getuid() != 0 or len(mapping) != 3 or mapping[0] != "0"
            or mapping[2] != "1" or int(mapping[1]) <= 0
            or ns("user") == host_user or ns("net") == host_net
            or not isinstance(links, list) or len(links) != 1
            or not isinstance(links[0], dict) or links[0].get("ifname") != "lo"):
        raise RuntimeError("disposable namespace not established")

def dropped():
    fields = dict(line.split(":", 1) for line in
                  Path("/proc/self/status").read_text().splitlines() if ":" in line)
    return (fields.get("NoNewPrivs", "").strip() == "1"
            and all(fields.get(key, "").strip() == "0000000000000000"
                    for key in ("CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb")))

def policy():
    return require([IP, "-4", "rule", "show"])

def priorities(text):
    return [line.split()[0] for line in text.splitlines() if line.strip()]

def connect_result(ip, port):
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as client:
            client.settimeout(1)
            client.connect((ip, port))
            client.sendall(b"gc")
            return "allowed" if client.recv(2, socket.MSG_WAITALL) == b"ok" else "unexpected"
    except OSError as exc:
        return "denied_permission" if exc.errno in (errno.EPERM, errno.EACCES) else "other_error"

def client(host_user, host_net, port, phase):
    namespace_check(host_user, host_net)
    if not dropped():
        raise RuntimeError("client capabilities not dropped")
    if phase not in ("baseline", "filtered"):
        raise RuntimeError("unknown test phase")
    if priorities(policy()) != (BASE if phase == "baseline" else FILTERED):
        raise RuntimeError("unexpected route policy")
    # This mutation targets only the ephemeral rule in our verified namespace.
    refused = None
    if phase == "filtered":
        refused = command([IP, "-4", "rule", "del", "pref", "20"]).returncode != 0
    return {"allowed": connect_result(ALLOWED, port),
            "denied": connect_result(DENIED, port),
            "capabilities_dropped": True,
            "route_change_refused": refused}

def unique_pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate receipt key")
        result[key] = value
    return result

def receipt(raw):
    if len(raw.encode("utf-8")) > LIMIT:
        raise ValueError("receipt exceeds bound")
    return json.loads(raw, object_pairs_hook=unique_pairs)

def client_run(host_user, host_net, port, phase):
    p = command([SETPRIV, "--bounding-set=-all", "--inh-caps=-all",
                 "--ambient-caps=-all", "--no-new-privs",
                 PYTHON, "-I", "-B", SELF, "--client", host_user,
                 host_net, str(port), phase], timeout=7)
    if p.returncode:
        raise RuntimeError("restricted client failed")
    return receipt(p.stdout)

def listen(ip, port):
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try:
        s.bind((ip, port))
        s.listen(4)
        return s
    except BaseException:
        s.close()
        raise

def serve(sockets, stop, counts, errors):
    try:
        while not stop.is_set():
            ready, _, _ = select.select(sockets, [], [], 0.1)
            for server in ready:
                with server.accept()[0] as peer:
                    peer.settimeout(1)
                    if peer.recv(2, socket.MSG_WAITALL) != b"gc":
                        raise RuntimeError("unexpected fixture input")
                    counts[sockets.index(server)] += 1
                    peer.sendall(b"ok")
    except (OSError, RuntimeError):
        errors.append("fixture_error")

def assess(before, after, counts, policy_unchanged):
    def matches(value, expected):
        # Reject type aliases, extra/missing keys, and untrusted status strings.
        return type(value) is dict and set(value) == set(expected) and all(
            type(value[k]) is type(v) and value[k] == v for k, v in expected.items())
    baseline_ok = matches(before, {"allowed": "allowed", "denied": "allowed",
                                  "capabilities_dropped": True, "route_change_refused": None})
    filtered_ok = matches(after, {"allowed": "allowed", "denied": "denied_permission",
                                  "capabilities_dropped": True, "route_change_refused": True})
    passed = (baseline_ok and filtered_ok and type(counts) is list
              and all(type(v) is int for v in counts) and counts == [2, 1]
              and policy_unchanged is True)
    return {"scope": "isolated-ipv4-route-policy", "status": "local_probe_passed" if passed else "blocked",
            "same_port_address_filter_qualified": passed,
            "production_egress_qualified": False, "network_enabled": False}

def child(host_user, host_net):
    namespace_check(host_user, host_net)
    require([IP, "link", "set", "lo", "up"])
    if priorities(policy()) != BASE:
        raise RuntimeError("unexpected initial route policy")
    with listen(ALLOWED, 0) as a, listen(DENIED, a.getsockname()[1]) as b:
        port = a.getsockname()[1]
        stop = threading.Event()
        counts = [0, 0]
        errors = []
        thread = threading.Thread(target=serve, args=([a, b], stop, counts, errors), daemon=True)
        thread.start()
        try:
            before = client_run(host_user, host_net, port, "baseline")
            # These changes exist only in the new namespace. No general host
            # route administration, veth, physical interface or public route.
            require([IP, "-4", "rule", "del", "pref", "0"])
            require([IP, "-4", "rule", "add", "pref", "10", "to", ALLOWED + "/32", "lookup", "local"])
            require([IP, "-4", "rule", "add", "pref", "20", "prohibit"])
            rules = policy()
            if priorities(rules) != FILTERED:
                raise RuntimeError("unexpected filtered route policy")
            after = client_run(host_user, host_net, port, "filtered")
            unchanged = policy() == rules
        finally:
            stop.set()
            thread.join(2)
        if thread.is_alive() or errors:
            raise RuntimeError("fixture cleanup or exchange failed")
        return assess(before, after, counts, unchanged)

def main():
    try:
        if len(sys.argv) == 6 and sys.argv[1] == "--client":
            port = int(sys.argv[4])
            if not 1024 <= port <= 65535:
                raise RuntimeError("invalid ephemeral port")
            print(json.dumps(client(sys.argv[2], sys.argv[3], port, sys.argv[5])))
            return 0
        if len(sys.argv) == 4 and sys.argv[1] == "--child":
            result = child(sys.argv[2], sys.argv[3])
            print(json.dumps(result))
            return 0 if result["status"] == "local_probe_passed" else 2
        if len(sys.argv) != 1 or os.getuid() == 0:
            raise RuntimeError("requires nonroot Linux host")
        before = policy()
        p = command([UNSHARE, "--user", "--map-root-user", "--net",
                     "--fork", "--kill-child", PYTHON, "-I", "-B", SELF,
                     "--child", ns("user"), ns("net")], timeout=25)
        result = receipt(p.stdout)
        if p.returncode != 0 or policy() != before or result != {
            "scope": "isolated-ipv4-route-policy", "status": "local_probe_passed",
            "same_port_address_filter_qualified": True,
            "production_egress_qualified": False, "network_enabled": False
        } or any(type(result[k]) is not bool for k in ("same_port_address_filter_qualified",
                                                       "production_egress_qualified", "network_enabled")):
            raise RuntimeError("address qualification failed")
        print(json.dumps(result, indent=2))
        return 0
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
        print(json.dumps({"scope": "isolated-ipv4-route-policy", "status": "blocked",
                          "same_port_address_filter_qualified": False,
                          "production_egress_qualified": False, "network_enabled": False}))
        return 2

if __name__ == "__main__":
    sys.exit(main())
