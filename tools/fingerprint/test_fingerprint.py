# SPDX-License-Identifier: GPL-2.0
from contextlib import redirect_stdout
from copy import deepcopy
import io
import json
from pathlib import Path
import subprocess
import sys
import os
import tempfile
import unittest

from fingerprint import classify, compare


HERE = Path(__file__).resolve().parent
HIT7 = Path(os.environ.get("HIT7_DIR", "/nonexistent/hit7"))  # holds memory.elf, serial.log, hit-captures/, usr/ (debuginfo)
MODULE_DEBUG = Path(os.environ.get("HIT7_MODULE_DEBUG", "/nonexistent/virtio_net.ko.debug"))


class ClassifierTest(unittest.TestCase):
    def setUp(self):
        self.fields = {
            "net_device": {
                "state_bits": {"NOCARRIER": False, "LINKWATCH_PENDING": False},
                "operstate": 6,
                "carrier_up_count": 1,
                "carrier_down_count": 1,
                "link_watch_list_empty": True,
            },
            "linkwatch": {"lweventlist_empty": True, "linkwatch_work_pending": False},
            "virtnet_info": {"status": 1, "config_work_pending": False},
            "virtio_device": {"config_change_pending": False},
            "host": {"libvirt_link": "up"},
            "networkd": {"last_carrier": "Lost carrier"},
        }

    def test_userspace_stale(self):
        self.assertEqual(classify(self.fields), ("A", None))

    def test_driver_cache_down(self):
        self.fields["net_device"]["state_bits"]["NOCARRIER"] = True
        self.fields["virtnet_info"]["status"] = 2  # ANNOUNCE without LINK_UP
        self.assertEqual(classify(self.fields), ("B", None))

    def test_driver_cache_up(self):
        self.fields["net_device"]["state_bits"]["NOCARRIER"] = True
        self.assertEqual(classify(self.fields), ("C", None))

    def test_pending_work_overrides_userspace_stale(self):
        for group, field, value in (
            ("net_device", "link_watch_list_empty", False),
            ("linkwatch", "lweventlist_empty", False),
            ("linkwatch", "linkwatch_work_pending", True),
            ("virtnet_info", "config_work_pending", True),
            ("virtio_device", "config_change_pending", True),
        ):
            with self.subTest(field=field):
                fields = deepcopy(self.fields)
                fields[group][field] = value
                self.assertEqual(classify(fields), ("D", None))
        self.fields["net_device"]["state_bits"]["LINKWATCH_PENDING"] = True
        self.assertEqual(classify(self.fields), ("D", None))

    def test_host_down(self):
        self.fields["host"]["libvirt_link"] = "down"
        self.assertEqual(classify(self.fields), ("E", None))

    def test_no_fault(self):
        for last_carrier in ("Gained carrier", "no carrier messages"):
            with self.subTest(last_carrier=last_carrier):
                self.fields["networkd"]["last_carrier"] = last_carrier
                self.assertEqual(classify(self.fields), ("none", None))

    def test_unexplained_loss(self):
        self.fields["net_device"]["carrier_up_count"] = 2
        label, reason = classify(self.fields)
        self.assertEqual(label, "unknown")
        self.assertIn("carrier counts=2/1", reason)

    def test_missing_evidence_is_unknown(self):
        self.fields["virtnet_info"]["config_work_pending"] = None
        self.assertEqual(classify(self.fields)[0], "unknown")
        self.fields["networkd"]["last_carrier"] = None
        self.assertEqual(classify(self.fields)[0], "unknown")


class CompareTest(unittest.TestCase):
    def test_exit_status_follows_classes(self):
        fields = {
            "hit_id": 7, "class": "A", "kernel_release": "test",
            "host": {"libvirt_link": "up"},
            "networkd": {"last_carrier": "Lost carrier"},
        }
        with tempfile.TemporaryDirectory(dir=HERE) as directory:
            first = Path(directory) / "first.json"
            second = Path(directory) / "second.json"
            first.write_text(json.dumps(fields))
            fields["hit_id"] = 8
            second.write_text(json.dumps(fields))
            table = io.StringIO()
            with redirect_stdout(table):
                self.assertEqual(compare([first, second]), 0)
            self.assertIn("7    A", table.getvalue())
            self.assertIn("8    A", table.getvalue())
            fields["class"] = "D"
            second.write_text(json.dumps(fields))
            with redirect_stdout(io.StringIO()):
                self.assertEqual(compare([first, second]), 1)


@unittest.skipUnless(HIT7.is_dir(), "hit 7 snapshot is unavailable")
class Hit7Test(unittest.TestCase):
    def test_extract(self):
        vmlinux = next((HIT7 / "usr").rglob("vmlinux"))
        module = MODULE_DEBUG
        with tempfile.TemporaryDirectory(dir=HERE) as directory:
            output = Path(directory) / "fingerprint.json"
            subprocess.run([
                sys.executable, "-B", HERE / "fingerprint.py", "extract", "--hit", HIT7,
                "--vmlinux", vmlinux, "--module-debug", module, "-o", output,
            ], check=True)
            hit = json.loads(output.read_text())

        # Frozen guest values and offsets recorded independently in hit7-dump.md.
        self.assertEqual(hit["hit_id"], 7)
        self.assertEqual(hit["kernel_release"], "7.3.4-300.fc45.x86_64")
        self.assertEqual(hit["device_lookup"], "init_net")
        dev = hit["net_device"]
        self.assertEqual(dev["state"], 0x3)
        self.assertEqual(dev["operstate"], 6)
        self.assertEqual((dev["carrier_up_count"], dev["carrier_down_count"]), (1, 1))
        self.assertEqual(dev["derived_flags"], 0x11043)
        self.assertEqual(hit["virtnet_info"]["status"], 1)
        self.assertEqual(hit["class"], "A")
        self.assertEqual(hit["unavailable"], {})
        offsets = hit["offsets"]["net_device"]
        self.assertEqual({key: offsets[key] for key in ("state", "operstate", "carrier_up_count")},
                         {"state": 168, "operstate": 792, "carrier_up_count": 744})
