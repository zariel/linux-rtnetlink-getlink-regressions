#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0
"""Fingerprint a frozen guest's virtio carrier state for the virtio carrier-loss investigation."""

import argparse
import json
import mmap
from pathlib import Path
import re
import struct
import subprocess

from snapshot import GuestMemory, SnapshotError, dump_file, expected_banner, layout
from snapshot import load_symbols, locate_banner


STATE_BITS = ("START", "PRESENT", "NOCARRIER", "LINKWATCH_PENDING", "DORMANT")
LINK_UP = 1  # VIRTIO_NET_S_LINK_UP
OPER_UP = 6  # IF_OPER_UP


def classify(fields):
    """Return the first matching class and an explanation for unknown."""
    dev = fields.get("net_device", {})
    linkwatch = fields.get("linkwatch", {})
    driver = fields.get("virtnet_info", {})
    virtio = fields.get("virtio_device", {})
    host = fields.get("host", {}).get("libvirt_link")
    carrier_line = fields.get("networkd", {}).get("last_carrier")
    bits = dev.get("state_bits", {})
    no_carrier = bits.get("NOCARRIER")
    status = driver.get("status")
    up_count = dev.get("carrier_up_count")
    watch_lists = (dev.get("link_watch_list_empty"), linkwatch.get("lweventlist_empty"))
    pending = (
        bits.get("LINKWATCH_PENDING"),
        linkwatch.get("linkwatch_work_pending"),
        driver.get("config_work_pending"),
        virtio.get("config_change_pending"),
    )

    if (no_carrier is False and dev.get("operstate") == OPER_UP
            and up_count is not None and up_count == dev.get("carrier_down_count")
            and all(value is True for value in watch_lists)
            and all(value is False for value in pending)
            and host == "up" and carrier_line == "Lost carrier"):
        return "A", None
    if no_carrier is True and status is not None and not status & LINK_UP and host == "up":
        return "B", None
    if no_carrier is True and status is not None and status & LINK_UP:
        return "C", None
    if any(pending) or any(value is False for value in watch_lists):
        return "D", None
    if host == "down":
        return "E", None
    if carrier_line in ("Gained carrier", "no carrier messages"):
        return "none", None

    gaps = fields.get("unavailable", {})
    if gaps:
        return "unknown", "; ".join(f"{field}: {why}" for field, why in gaps.items())
    if carrier_line is None:
        return "unknown", "networkd carrier history is unavailable"
    return "unknown", (
        f"Lost carrier with NOCARRIER={no_carrier}, operstate={dev.get('operstate')}, "
        f"carrier counts={up_count}/{dev.get('carrier_down_count')}, "
        f"virtio status={status}, libvirt link={host}, and no confirmed pending work"
    )


def netif_flags(dev):
    # include/uapi/linux/if.h and net/core/dev.c:netif_get_flags().
    promisc_allmulti = 0x100 | 0x200
    running, lower_up, dormant = 0x40, 0x10000, 0x20000
    flags = (dev["flags"] & ~(promisc_allmulti | running | lower_up | dormant)
             | dev["gflags"] & promisc_allmulti)
    state = dev["state_bits"]
    if state["START"]:
        if dev["operstate"] in (0, OPER_UP):
            flags |= running
        if not state["NOCARRIER"]:
            flags |= lower_up
        if state["DORMANT"]:
            flags |= dormant
    return flags


class Kernel:
    def __init__(self, memory, vmlinux, module, release_hint):
        self.memory = memory
        self.vmlinux = vmlinux
        self.module = module
        self.symbols = load_symbols(vmlinux)
        if "linux_banner" not in self.symbols:
            raise SnapshotError("linux_banner is missing from the kernel symbols")
        banner = self.symbols["linux_banner"]
        self.slide, self.release = locate_banner(
            memory, banner, expected_banner(vmlinux, banner), release_hint
        )
        self.offsets = {}

    def symbol(self, name):
        if name not in self.symbols:
            raise SnapshotError(f"kernel symbol {name} is unavailable")
        return self.symbols[name] + self.slide

    def member(self, kind, name):
        path = self.module if kind == "virtnet_info" and self.module else self.vmlinux
        _, members = layout(path, kind)
        if name not in members:
            raise SnapshotError(f"{kind}.{name} is absent from {path.name}")
        offset, width = members[name]
        self.offsets.setdefault(kind, {})[name] = offset
        return offset, width

    def member_address(self, address, kind, name):
        offset, _ = self.member(kind, name)
        return address + offset

    def number(self, address, kind, name):
        offset, width = self.member(kind, name)
        return self.memory.number(address + offset, width)

    def list_empty(self, head):
        return all(self.number(head, "list_head", member) == head for member in ("next", "prev"))

    def work_pending(self, work):
        return bool(self.number(work, "work_struct", "data") & 1)  # WORK_STRUCT_PENDING_BIT

    def device_name(self, address):
        offset, width = self.member("net_device", "name")
        return self.memory.read(address + offset, width).split(b"\0", 1)[0]

    def device_mac(self, address):
        ptr = self.number(address, "net_device", "dev_addr")
        return self.memory.read(ptr, 6).hex(":")

    def list_device(self, name):
        head = self.member_address(self.symbol("init_net"), "net", "dev_base_head")
        offset, _ = self.member("net_device", "dev_list")
        entry = self.number(head, "list_head", "next")
        seen = set()
        while entry != head:
            if entry in seen or len(seen) >= 65536:
                raise SnapshotError("init_net device list did not return to its head")
            seen.add(entry)
            device = entry - offset
            if self.device_name(device) == name:
                return device
            entry = self.number(entry, "list_head", "next")
        raise SnapshotError(f"{name.decode()} is absent from init_net")

    def scan_device(self, name, mac):
        base = self.memory.number(self.symbol("page_offset_base"))
        offset, _ = self.member("net_device", "name")
        candidates = []
        for physical_name in self.memory.scan(name + b"\0"):
            physical = physical_name - offset
            if physical < 0 or physical % 32:
                continue
            address = base + physical
            try:
                if self.memory.translate(address) != physical:
                    continue
                if self.number(address, "net_device", "reg_state") != 1:  # NETREG_REGISTERED
                    continue
                if not 0 < self.number(address, "net_device", "ifindex") < 2**31:
                    continue
                if mac and self.device_mac(address) != mac:
                    continue
            except SnapshotError:
                continue
            candidates.append(address)
        if len(candidates) != 1:
            raise SnapshotError(f"physical scan found {len(candidates)} registered candidates")
        return candidates[0]

    def find_device(self, name, mac):
        name = name.encode()
        _, width = self.member("net_device", "name")
        if not name or b"\0" in name or len(name) >= width:
            raise SnapshotError("invalid net_device name")
        try:
            address = self.list_device(name)
            if mac and self.device_mac(address) != mac:
                raise SnapshotError("init_net device MAC differs from hit capture")
            return address, "init_net"
        except SnapshotError as list_error:
            try:
                return self.scan_device(name, mac), "physical scan"
            except SnapshotError as scan_error:
                raise SnapshotError(f"{list_error}; {scan_error}") from scan_error

    def private_address(self, device):
        size, members = layout(self.vmlinux, "net_device")
        if "priv" in members:
            return self.member_address(device, "net_device", "priv")
        # Earlier netdev_priv() implementations rounded sizeof(net_device) to NETDEV_ALIGN.
        return device + ((size + 31) & ~31)


def observe(unavailable, label, read):
    try:
        return read()
    except SnapshotError as error:
        unavailable[label] = str(error)
        return None


def inspect_guest(kernel, address, result):
    missing = result["unavailable"]
    dev = {"name": kernel.device_name(address).decode()}
    for name in ("ifindex", "state", "flags", "gflags", "operstate", "link_mode",
                 "carrier_up_count", "carrier_down_count"):
        dev[name] = kernel.number(address, "net_device", name)
    dev["state_bits"] = {name: bool(dev["state"] & (1 << bit))
                         for bit, name in enumerate(STATE_BITS)}
    dev["derived_flags"] = netif_flags(dev)
    dev["link_watch_list_empty"] = observe(missing, "net_device.link_watch_list_empty", lambda:
        kernel.list_empty(kernel.member_address(address, "net_device", "link_watch_list")))
    result["net_device"] = dev

    result["linkwatch"] = {
        "lweventlist_empty": observe(missing, "linkwatch.lweventlist_empty",
                                    lambda: kernel.list_empty(kernel.symbol("lweventlist"))),
        "linkwatch_flags": observe(missing, "linkwatch.linkwatch_flags",
                                   lambda: kernel.memory.number(kernel.symbol("linkwatch_flags"))),
        "linkwatch_work_pending": observe(missing, "linkwatch.linkwatch_work_pending", lambda:
            kernel.work_pending(kernel.member_address(
                kernel.symbol("linkwatch_work"), "delayed_work", "work"))),
    }

    def virtio_pointer():
        if kernel.number(private, "virtnet_info", "dev") != address:
            raise SnapshotError("virtnet_info.dev does not point back to the selected device")
        vdev = kernel.number(private, "virtnet_info", "vdev")
        if kernel.number(vdev, "virtio_device", "priv") != private:
            raise SnapshotError("virtio_device.priv does not point back to virtnet_info")
        return vdev

    private = kernel.private_address(address)
    vdev = observe(missing, "virtio binding", virtio_pointer)
    result["virtnet_info"] = dict.fromkeys(("status", "config_work_pending"))
    result["virtio_device"] = dict.fromkeys(
        ("config_core_enabled", "config_driver_disabled", "config_change_pending", "failed"))
    if vdev is None:
        return
    result["virtnet_info"] = {
        "status": observe(missing, "virtnet_info.status",
                          lambda: kernel.number(private, "virtnet_info", "status")),
        "config_work_pending": observe(missing, "virtnet_info.config_work_pending", lambda:
            kernel.work_pending(kernel.member_address(private, "virtnet_info", "config_work"))),
    }
    for name in result["virtio_device"]:
        result["virtio_device"][name] = observe(
            missing, f"virtio_device.{name}", lambda: bool(kernel.number(vdev, "virtio_device", name))
        )


def read_capture(path, missing):
    if path.is_file():
        return path.read_text(errors="replace")
    missing[path.name] = "capture file is missing"
    return None


def host_capture(captures, mac, missing):
    link = read_capture(captures / "domif-getlink.txt", missing) or ""
    link_rows = [state for target, state in re.findall(r"^(\S+)\s+(up|down)\s*$", link, re.M)
                 if mac is None or target.lower() == mac]
    if len(link_rows) != 1:
        missing["host.libvirt_link"] = "no unique up/down observation for the selected MAC"
    tap = read_capture(captures / "tap-ip.txt", missing) or ""
    header = re.search(r"^\d+: (\S+): <([^>]*)>[^\n]*\bstate (\S+)", tap, re.M)
    bridge = re.search(r"\bbridge_slave state (\S+)", tap)
    tap_state = None
    if header:
        flags = header[2].split(",")
        tap_state = {
            "name": header[1], "flags": flags, "operstate": header[3],
            "admin_up": "UP" in flags, "lower_up": "LOWER_UP" in flags,
            "bridge_port_state": bridge[1] if bridge else None,
        }
    else:
        missing["host.tap"] = "no ip link observation for the tap"
    return {"libvirt_link": link_rows[0] if len(link_rows) == 1 else None, "tap": tap_state}


def networkd_capture(serial, name, missing):
    text = read_capture(serial, missing)
    aliases = {"enp1s0", "eth0", name}
    names = "|".join(map(re.escape, sorted(aliases)))
    tail = re.compile(rf"\b(?:{names})\b")
    carrier_names = names if name in {"enp1s0", "eth0"} else re.escape(name)
    carrier = re.compile(
        rf"\bsystemd-networkd(?:\[\d+\])?:\s+(?:{carrier_names}):\s+"
        r"(Lost carrier|Gained carrier)\s*[.!]?\s*$"
    )
    lines = [] if text is None else text.splitlines()
    events = [match[1] for line in lines if (match := carrier.search(line))]
    return {
        "tail": [line for line in lines if tail.search(line)][-15:],
        "last_carrier": events[-1] if events else None if text is None else "no carrier messages",
    }


def extract(args):
    hit = args.hit
    captures = hit / "hit-captures"
    result = {"unavailable": {}}
    missing = result["unavailable"]
    record = json.loads(read_capture(captures / "hit.json", missing) or "{}")
    name = args.dev or record.get("guest_interface") or "enp1s0"
    mac = record.get("mac")
    if args.dev and name != record.get("guest_interface"):
        mac = None
    with dump_file(hit) as path, open(path, "rb") as file:
        with mmap.mmap(file.fileno(), 0, access=mmap.ACCESS_READ) as image:
            kernel = Kernel(GuestMemory(image), args.vmlinux, args.module_debug, record.get("kernel"))
            result["hit_id"] = record.get("iteration", hit.name)
            result["kernel_release"] = kernel.release
            device = observe(missing, "net_device", lambda: kernel.find_device(name, mac))
            if device is not None:
                address, result["device_lookup"] = device
                mac = observe(missing, "net_device.mac", lambda: kernel.device_mac(address)) or mac
                inspect_guest(kernel, address, result)
            result["offsets"] = kernel.offsets

    result["host"] = host_capture(captures, mac, missing)
    result["networkd"] = networkd_capture(hit / "serial.log", name, missing)
    result["class"], reason = classify(result)
    if reason is not None:
        result["reason"] = reason
    args.output.write_text(json.dumps(result, indent=2) + "\n")
    return 0


def compare(files):
    headings = ("hit", "class", "kernel", "dev", "state", "operstate", "up/down", "vi status",
                "libvirt", "networkd")
    rows = [headings]
    for path in files:
        item = json.loads(path.read_text())
        dev = item.get("net_device", {})
        status = item.get("virtnet_info", {}).get("status")
        counts = (dev.get("carrier_up_count"), dev.get("carrier_down_count"))
        rows.append((
            item["hit_id"], item["class"], item["kernel_release"], dev.get("name"),
            hex(dev["state"]) if "state" in dev else None, dev.get("operstate"),
            "/".join(str(count) for count in counts) if None not in counts else None,
            hex(status) if status is not None else None, item["host"]["libvirt_link"],
            item["networkd"]["last_carrier"],
        ))
    strings = [tuple("?" if value is None else str(value) for value in row) for row in rows]
    widths = [max(map(len, column)) for column in zip(*strings)]
    for row in strings:
        print("  ".join(value.ljust(width) for value, width in zip(row, widths)).rstrip())
    return int(len({row[1] for row in rows[1:]}) > 1)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    extraction = commands.add_parser("extract")
    extraction.add_argument("--hit", type=Path, required=True)
    extraction.add_argument("--vmlinux", type=Path, required=True)
    extraction.add_argument("--module-debug", type=Path)
    extraction.add_argument("--dev")
    extraction.add_argument("-o", "--output", type=Path, required=True)
    comparison = commands.add_parser("compare")
    comparison.add_argument("files", type=Path, nargs="+")
    args = parser.parse_args()
    try:
        return extract(args) if args.command == "extract" else compare(args.files)
    except (OSError, ValueError, KeyError, struct.error, subprocess.CalledProcessError) as error:
        parser.exit(2, f"fingerprint: {error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
