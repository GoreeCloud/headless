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
        fam_base = {"direct": dict(module.FAMILY_BASELINE), "child": dict(module.FAMILY_BASELINE)}
        fam = {"direct": dict(module.FAMILY_DENIAL), "child": dict(module.FAMILY_DENIAL)}
        ipc = {"abi": 8, "baseline": "allowed", "outside": "denied_permission",
               "inside": "allowed", "child": {"outside": "denied_permission", "inside": "allowed"}}
        paths = {"baseline": {"permitted": "allowed", "masked": "allowed", "mount_namespace_distinct": False},
                 "masked": {"permitted": "allowed", "masked": "denied_path", "mount_namespace_distinct": True},
                 "post": {"permitted": "allowed", "masked": "allowed"}}
        combined = {"startup": "admitted", "final": "admitted", "no_new_privileges": True,
                    "before": dict(module.MASKED_PATH_EXPECTED), "after": dict(module.MASKED_PATH_EXPECTED),
                    "ipc": ipc, "family": fam}
        r = module.assess(baseline, address, port, fam_base, fam, ipc, paths,
                          dict(module.DESCRIPTOR_EXPECTED), combined)
        self.assertTrue(r["combined_offline_control_qualified"])
        self.assertFalse(r["chromium_worker_qualified"])
        for bad in (None, {}, {**combined, "startup": "refused"},
                    {**combined, "final": "refused"}, {**combined, "no_new_privileges": 1},
                    {**combined, "after": {**module.MASKED_PATH_EXPECTED, "mount_namespace_distinct": 1}},
                    {**combined, "ipc": {**ipc, "outside": "allowed"}},
                    {**combined, "family": fam_base}, {**combined, "extra": True}):
            result = module.assess(baseline, address, port, fam_base, fam, ipc, paths,
                                   dict(module.DESCRIPTOR_EXPECTED), bad)
            self.assertEqual(result["status"], "blocked")
            self.assertFalse(result["combined_offline_control_qualified"])
            self.assertFalse(result["chromium_worker_qualified"])
            self.assertFalse(result["network_enabled"])
        self.assertFalse(module.assess(baseline, address, port, fam_base, fam, ipc, {},
                                       dict(module.DESCRIPTOR_EXPECTED), combined)["combined_offline_control_qualified"])
        self.assertEqual(r["status"], "local_probes_passed")
        self.assertTrue(r["socket_family_filter_qualified"])
        self.assertTrue(r["abstract_ipc_scope_qualified"])
        self.assertTrue(r["pathname_ipc_scope_qualified"])
        self.assertTrue(r["descriptor_admission_qualified"])
        self.assertFalse(r["production_egress_qualified"])
        self.assertFalse(r["network_enabled"])
        self.assertEqual(module.assess({}, address, port)["status"], "blocked")
        self.assertEqual(module.assess(baseline, address, {})["status"], "blocked")
        self.assertEqual(module.assess(baseline, address, {**port, "child_denied_port": "allowed"})["status"], "blocked")

    def test_family_gate_requires_baseline_and_inheritance(self):
        baseline = {"allowed_address": "allowed", "denied_address": "allowed"}
        address = {"allowed_address": "allowed", "denied_address": "denied_permission"}
        port = {"abi": 8, "baseline": ["allowed", "allowed"], "allowed_port": "allowed",
                "denied_port": "denied_permission", "bind": "denied_permission",
                "child_denied_port": "denied_permission"}
        good_base = {"direct": dict(module.FAMILY_BASELINE), "child": dict(module.FAMILY_BASELINE)}
        good = {"direct": dict(module.FAMILY_DENIAL), "child": dict(module.FAMILY_DENIAL)}
        self.assertTrue(module.assess(baseline, address, port, good_base, good)["socket_family_filter_qualified"])
        for bad in (None, [], {}, good_base,
                    {**good, "child": dict(module.FAMILY_BASELINE)},
                    {**good, "direct": {**module.FAMILY_DENIAL, "ipv6_udp": "error_1"}},
                    {**good, "direct": {**module.FAMILY_DENIAL, "ipv4_tcp": []}},
                    {**good, "extra": True}):
            result = module.assess(baseline, address, port, good_base, bad)
            self.assertEqual(result["status"], "blocked")
            self.assertFalse(result["socket_family_filter_qualified"])
            self.assertFalse(result["network_enabled"])
        self.assertFalse(module.assess(baseline, address, port, good, good)["socket_family_filter_qualified"])

    def test_ipc_scope_requires_real_baseline_denial_and_inheritance(self):
        baseline = {"allowed_address": "allowed", "denied_address": "allowed"}
        address = {"allowed_address": "allowed", "denied_address": "denied_permission"}
        port = {"abi": 8, "baseline": ["allowed", "allowed"], "allowed_port": "allowed",
                "denied_port": "denied_permission", "bind": "denied_permission",
                "child_denied_port": "denied_permission"}
        base = {"direct": dict(module.FAMILY_BASELINE), "child": dict(module.FAMILY_BASELINE)}
        family = {"direct": dict(module.FAMILY_DENIAL), "child": dict(module.FAMILY_DENIAL)}
        good = {"abi": 8, "baseline": "allowed", "outside": "denied_permission",
                "inside": "allowed", "child": {"outside": "denied_permission", "inside": "allowed"}}
        for bad in (None, [], {}, {**good, "abi": True}, {**good, "abi": 5},
                    {**good, "baseline": "error_111"}, {**good, "outside": "allowed"},
                    {**good, "inside": "denied_permission"}, {**good, "child": []},
                    {**good, "child": {"outside": "allowed", "inside": "allowed"}},
                    {**good, "extra": True}):
            result = module.assess(baseline, address, port, base, family, bad)
            self.assertEqual(result["status"], "blocked")
            self.assertFalse(result["abstract_ipc_scope_qualified"])
            self.assertFalse(result["network_enabled"])
        self.assertTrue(module.assess(baseline, address, port, base, family, good)["abstract_ipc_scope_qualified"])

    def test_path_scope_requires_both_controls_and_distinct_mount_namespace(self):
        good = {"baseline": {"permitted": "allowed", "masked": "allowed", "mount_namespace_distinct": False},
                "masked": {"permitted": "allowed", "masked": "denied_path", "mount_namespace_distinct": True},
                "post": {"permitted": "allowed", "masked": "allowed"}}
        self.assertTrue(module.path_qualified(good))
        for bad in (None, [], {}, {**good, "extra": True},
                    {**good, "baseline": {**good["baseline"], "masked": "denied_path"}},
                    {**good, "masked": {**good["masked"], "masked": "error_111"}},
                    {**good, "masked": {**good["masked"], "mount_namespace_distinct": 1}},
                    {**good, "masked": {**good["masked"], "mount_namespace_distinct": False}},
                    {**good, "post": {"permitted": "allowed", "masked": "denied_path"}}):
            self.assertFalse(module.path_qualified(bad))
            self.assertFalse(module.assess({}, {}, {}, paths=bad)["pathname_ipc_scope_qualified"])
        with self.assertRaises(ValueError):
            module.path_root("/tmp/other-service")
        self.assertFalse(module.assess({}, {}, {}, paths=good)["network_enabled"])

    def test_descriptor_gate_and_snapshot_failure(self):
        from unittest.mock import patch
        good = dict(module.DESCRIPTOR_EXPECTED)
        self.assertTrue(module.assess({}, {}, {}, descriptors=good)["descriptor_admission_qualified"])
        for bad in (None, [], {}, {**good, "extra_socket": "admitted"},
                    {**good, "socket_stdio": "indeterminate"},
                    {**good, "extra_file": True}, {**good, "direct": "refused"},
                    {**good, "extra": True}):
            result = module.assess({}, {}, {}, descriptors=bad)
            self.assertFalse(result["descriptor_admission_qualified"])
            self.assertEqual(result["status"], "blocked")
            self.assertFalse(result["network_enabled"])
        pipe = (module.stat.S_IFIFO, 1, 2, 0)
        snap = dict.fromkeys((0, 1, 2), pipe)
        with patch.object(module, "descriptor_snapshot", return_value=snap):
            self.assertEqual(module.descriptor_admission(), "admitted")
        with patch.object(module, "descriptor_snapshot", return_value={**snap, 7: pipe}):
            self.assertEqual(module.descriptor_admission(), "refused")
        with patch.object(module, "descriptor_snapshot", side_effect=[snap, {**snap, 7: pipe}]):
            self.assertEqual(module.descriptor_admission(), "indeterminate")
        with patch.object(module, "descriptor_snapshot", side_effect=ValueError):
            self.assertEqual(module.descriptor_admission(), "indeterminate")

    def test_malformed_receipts_fail_closed(self):
        baseline = {"allowed_address": "allowed", "denied_address": "allowed"}
        address = {"allowed_address": "allowed", "denied_address": "denied_permission"}
        port = {"abi": 8, "baseline": ["allowed", "allowed"], "allowed_port": "allowed",
                "denied_port": "denied_permission", "bind": "denied_permission",
                "child_denied_port": "denied_permission"}
        for invalid in (None, [], "receipt", {"denied_address": []},
                        {**address, "denied_address": []}, {**address, "extra": True}):
            self.assertEqual(module.assess(baseline, invalid, port)["status"], "blocked")
        for invalid in (None, [], {**port, "abi": True}, {**port, "abi": 3},
                        {**port, "extra": True}):
            self.assertEqual(module.assess(baseline, address, invalid)["status"], "blocked")
        with self.assertRaises(ValueError):
            module.json.loads('{"abi":4,"abi":8}', object_pairs_hook=module.unique_receipt)

if __name__ == "__main__":
    unittest.main()
