#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import io
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("handoff", Path(__file__).with_name("verify-pipe-handoff.py"))
handoff = importlib.util.module_from_spec(spec)
spec.loader.exec_module(handoff)

class PayloadTests(unittest.TestCase):
    def test_exact_bytes(self):
        for raw in (b"", b"<script>literal</script>", "Unicode — text".encode(), b"x" * handoff.MAX_BYTES):
            self.assertEqual(handoff.bounded_text(io.BytesIO(raw)), raw)

    def test_invalid(self):
        for raw in (b"x" * (handoff.MAX_BYTES + 1), b"\xff", b"\xc0\xaf", b"\xed\xa0\x80"):
            with self.assertRaises(ValueError):
                handoff.bounded_text(io.BytesIO(raw))

if __name__ == "__main__":
    unittest.main()
