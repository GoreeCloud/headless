#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import unittest
from pathlib import Path
spec = importlib.util.spec_from_file_location("egress", Path(__file__).with_name("verify-egress.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

class Gate(unittest.TestCase):
    def test_no_false_qualification(self):
        baseline = {"allowed_address": "allowed", "denied_address": "allowed"}
        port = {"abi": 8, "baseline": ["allowed", "allowed"], "allowed_port": "allowed",
                "denied_port": "denied_permission", "bind": "denied_permission",
                "child_denied_port": "denied_permission"}
        for address in ({}, baseline, {"allowed_address": "allowed", "denied_address": "error_111"},
                        {"allowed_address": "denied_timeout", "denied_address": "denied_timeout"}):
            r = module.assess(baseline, address, port)
            self.assertEqual(r["status"], "blocked")
            self.assertFalse(r["address_filter_qualified"])
            self.assertTrue(r["tcp_port_filter_qualified"])
            self.assertFalse(r["network_enabled"])
        address = {"allowed_address": "allowed", "denied_address": "denied_timeout"}
        r = module.assess(baseline, address, port)
        self.assertEqual(r["status"], "local_probes_passed")
        self.assertFalse(r["production_egress_qualified"])
        self.assertFalse(r["network_enabled"])
        self.assertEqual(module.assess({}, address, port)["status"], "blocked")
        self.assertEqual(module.assess(baseline, address, {})["status"], "blocked")
        self.assertEqual(module.assess(baseline, address, {**port, "child_denied_port": "allowed"})["status"], "blocked")

if __name__ == "__main__":
    unittest.main()
