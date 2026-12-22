#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("address_probe", Path(__file__).with_name("verify-address-namespace.py"))
probe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probe)

class AddressGateTests(unittest.TestCase):
    def test_gate(self):
        before = {"allowed": "allowed", "denied": "allowed",
                  "capabilities_dropped": True, "route_change_refused": None}
        after = {"allowed": "allowed", "denied": "denied_permission",
                 "capabilities_dropped": True, "route_change_refused": True}
        r = probe.assess(before, after, [2, 1], True)
        self.assertEqual(r["status"], "local_probe_passed")
        self.assertIs(r["same_port_address_filter_qualified"], True)
        self.assertIs(r["production_egress_qualified"], False)
        self.assertIs(r["network_enabled"], False)
        for a, b, counts, stable in [
            ({}, after, [2, 1], True),
            (before, {**after, "denied": "allowed"}, [2, 1], True),
            (before, {**after, "denied": "other_error"}, [2, 1], True),
            (before, {**after, "route_change_refused": False}, [2, 1], True),
            (before, {**after, "capabilities_dropped": 1}, [2, 1], True),
            (before, after, [2, True], True),
            (before, after, [2, 2], True),
            (before, after, [2, 1], False),
            (before, after, [2, 1], 1),
        ]:
            r = probe.assess(a, b, counts, stable)
            self.assertEqual(r["status"], "blocked")
            self.assertIs(r["network_enabled"], False)

    def test_receipts(self):
        with self.assertRaises(ValueError):
            probe.receipt('{"status":"blocked","status":"local_probe_passed"}')
        with self.assertRaises(ValueError):
            probe.receipt(" " * (probe.LIMIT + 1))

if __name__ == "__main__":
    unittest.main()
