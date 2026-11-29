# SPDX-License-Identifier: GPL-2.0
"""Read x86-64 QEMU guest RAM and resolve Linux debug information."""

from contextlib import contextmanager
from functools import cache
import mmap
import re
import struct
import subprocess
import tempfile


class SnapshotError(ValueError):
    pass


def load_symbols(vmlinux):
    names = {"linux_banner", "init_net", "page_offset_base",
             "lweventlist", "linkwatch_flags", "linkwatch_work"}
    symbols = {}
    for path in (vmlinux.with_name("System.map"), vmlinux):
        if path == vmlinux:
            result = subprocess.run(["eu-nm", "-P", path], text=True, capture_output=True)
            if result.returncode and "linux_banner" not in symbols:
                raise SnapshotError(result.stderr.strip() or f"cannot read symbols from {path}")
            entries = (line.split() for line in result.stdout.splitlines())
        elif path.is_file():
            entries = (line.split()[::-1] for line in path.read_text().splitlines())
        else:
            continue
        for entry in entries:
            if len(entry) >= 3 and entry[0] in names and entry[1] != "U":
                symbols.setdefault(entry[0], int(entry[2], 16))
        if names <= symbols.keys():
            break
    return symbols


# pahole indents direct members by one tab and prints byte offset and size.
_MEMBER = re.compile(
    r"^\t[^\s].*?(?:\s|\*)(\w+)(?:\[[^\]]*\])*"
    r"(?:\s+__attribute__.*)?;\s*/\*\s*(\d+)\s+(\d+)\s*\*/$",
    re.MULTILINE,
)


@cache
def layout(path, name):
    result = subprocess.run(["pahole", "-C", name, path], text=True, capture_output=True)
    size = re.search(r"/\* size: (\d+),", result.stdout)
    if result.returncode or not size:
        detail = result.stderr.strip() or f"no layout for {name}"
        raise SnapshotError(f"{path.name}: {detail}")
    members = {
        member: (int(offset), int(width))
        for member, offset, width in _MEMBER.findall(result.stdout)
    }
    return int(size[1]), members


@contextmanager
def dump_file(hit):
    plain = hit / "memory.elf"
    if plain.is_file():
        yield plain
        return

    compressed = hit / "memory.elf.zst"
    if not compressed.is_file():
        raise SnapshotError(f"no memory.elf or memory.elf.zst in {hit}")
    with tempfile.NamedTemporaryFile(dir=hit, prefix=".fingerprint-", suffix=".elf") as tmp:
        subprocess.run(["zstd", "-d", "-c", "--", compressed], stdout=tmp, check=True)
        yield tmp.name


def program_headers(image, elf_type):
    if image[:7] != b"\x7fELF\x02\x01\x01":
        raise SnapshotError("expected little-endian ELF64")
    kind, machine = struct.unpack_from("<HH", image, 16)
    if kind != elf_type or machine != 62:
        raise SnapshotError("unexpected ELF type or architecture (expected x86-64)")
    offset, = struct.unpack_from("<Q", image, 32)
    stride, count = struct.unpack_from("<HH", image, 54)
    if stride < 56 or offset + stride * count > len(image) or count == 0xffff:
        raise SnapshotError("invalid or unsupported ELF program header table")
    for index in range(count):
        kind, _, start, virtual, physical, size, _, _ = struct.unpack_from(
            "<II6Q", image, offset + stride * index
        )
        yield kind, start, virtual, physical, size


def expected_banner(vmlinux, address):
    """Read the link-time banner when the debug ELF retains loadable data."""
    with vmlinux.open("rb") as file, mmap.mmap(file.fileno(), 0, access=mmap.ACCESS_READ) as image:
        for kind, start, virtual, _, size in program_headers(image, 2):
            if kind != 1 or not virtual <= address < virtual + size:
                continue
            offset = start + address - virtual
            banner = image[offset:min(start + size, offset + 512)].split(b"\0", 1)[0]
            if banner.startswith(b"Linux version "):
                return banner
    return None


class GuestMemory:
    def __init__(self, image):
        self.image = image
        self.segments = []
        cpu = None
        for kind, offset, _, physical, size in program_headers(image, 4):
            if offset + size > len(image):
                raise SnapshotError("truncated ELF segment")
            if kind == 1 and size:
                self.segments.append((physical, physical + size, offset))
            elif kind == 4 and cpu is None:
                cpu = self.cpu_note(offset, offset + size)
        if cpu is None or not self.segments:
            raise SnapshotError("dump must contain guest RAM and a QEMU x86 CPU note")
        cr3, cr4 = cpu
        self.root = cr3 & self.page_mask
        self.levels = (48, 39, 30, 21, 12) if cr4 & (1 << 12) else (39, 30, 21, 12)

    page_mask = ((1 << 52) - 1) & ~4095

    def cpu_note(self, offset, end):
        while offset + 12 <= end:
            name_size, desc_size, _ = struct.unpack_from("<III", self.image, offset)
            name_start = offset + 12
            desc = name_start + ((name_size + 3) & ~3)
            offset = desc + ((desc_size + 3) & ~3)
            if offset > end:
                raise SnapshotError("truncated ELF note")
            if self.image[name_start:name_start + name_size] == b"QEMU\0":
                # QEMU's x86 QEMUCPUState v1 stores CR3 and CR4 here.
                version, size = struct.unpack_from("<II", self.image, desc) if desc_size >= 8 else (0, 0)
                if version != 1 or not 432 <= size <= desc_size:
                    raise SnapshotError("unsupported QEMU x86 CPU note")
                return struct.unpack_from("<QQ", self.image, desc + 416)
        return None

    def physical(self, address, size):
        for start, end, offset in self.segments:
            if start <= address and address + size <= end:
                pos = offset + address - start
                return self.image[pos:pos + size]
        raise SnapshotError(f"physical address {address:#x} is outside captured RAM")

    def translate(self, address):
        table = self.root
        for shift in self.levels:
            entry_address = table + ((address >> shift) & 511) * 8
            entry = int.from_bytes(self.physical(entry_address, 8), "little")
            if not entry & 1:
                raise SnapshotError(f"unmapped virtual address {address:#x}")
            table = entry & self.page_mask
            if shift == 12 or (shift in (30, 21) and entry & 128):
                mask = (1 << shift) - 1
                return (table & ~mask) | (address & mask)
        raise AssertionError("page walk must end at a leaf")

    def read(self, address, size):
        data = bytearray()
        while size:
            chunk = min(size, 4096 - address % 4096)
            data.extend(self.physical(self.translate(address), chunk))
            address += chunk
            size -= chunk
        return data

    def number(self, address, size=8):
        return int.from_bytes(self.read(address, size), "little")

    def scan(self, needle):
        for start, end, offset in self.segments:
            pos = offset
            while (pos := self.image.find(needle, pos, offset + end - start)) != -1:
                yield start + pos - offset
                pos += 1


def locate_banner(memory, address, expected, release_hint):
    # x86-64 relocates the kernel in 2 MiB increments within its 2 GiB window.
    prefix = expected + b"\0" if expected else b"Linux version "
    matches = []
    for slide in range(0, 1 << 31, 1 << 21):
        try:
            location = address + slide
            if memory.read(location, len(prefix)) != prefix:
                continue
            banner = bytearray()
            while len(banner) < 512:
                chunk = min(512 - len(banner), 4096 - (location + len(banner)) % 4096)
                part = memory.read(location + len(banner), chunk)
                banner.extend(part.split(b"\0", 1)[0])
                if b"\0" in part:
                    break
        except SnapshotError:
            continue
        match = re.match(rb"Linux version ([!-~]+) ", banner)
        if match:
            release = match[1].decode("ascii")
            if not release_hint or release == release_hint:
                matches.append((slide, release))
    if len(matches) != 1:
        raise SnapshotError(f"expected one matching linux_banner, found {len(matches)}")
    return matches[0]
