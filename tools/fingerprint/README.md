# Virtio carrier fingerprint

Use this developer diagnostic to compare frozen x86-64 QEMU guests captured
for the virtio carrier-loss investigation. The extractor reads guest RAM, the serial log,
and saved host observations offline. Supply the matching kernel's `vmlinux`,
with BTF or DWARF, and the matching `virtio_net.ko.debug` if the driver is a
module. A sibling `System.map` can supply symbols. The extractor resolves
structure layouts with `pahole` and looks up the device in `init_net` before
falling back to a physical scan for a unique registered device.

Enter the offline tool shell, then set the paths to your capture and debug files.

```sh
nix shell --offline nixpkgs#python3 nixpkgs#pahole nixpkgs#zstd nixpkgs#elfutils \
  --option builders '' -c bash

python3 fingerprint.py extract --hit "$hit" --vmlinux "$vmlinux" \
  --module-debug "$module_debug" -o "$hit/fingerprint.json"
python3 fingerprint.py compare "$hit/fingerprint.json" "$other/fingerprint.json"
python3 -m unittest
```

Omit `--module-debug` for a built-in driver. The extractor takes the device name
from `hit-captures/hit.json` and defaults to `enp1s0`. Pass `--dev` to select a
different interface. If only `memory.elf.zst` exists, the extractor streams it
into a temporary file in the hit directory and removes that file on exit.
`compare` returns 0 when the classes agree and 1 when they differ. The tests run
the hit 7 golden check when the original capture is present.

## Classification

The first matching rule wins. Host link up or down comes from
`domif-getlink.txt`. The report also records tap flags, operational state, and
bridge forwarding state from `tap-ip.txt`.

| Class | Rule |
| --- | --- |
| A | `NOCARRIER` is clear, operstate is UP, carrier counts are equal, both linkwatch lists are empty, no work or config change is pending, the host link is up, and networkd last logged `Lost carrier`. The kernel has carrier and networkd's last report is stale. |
| B | `NOCARRIER` is set, the virtio driver cache lacks `LINK_UP`, and the host link is up. |
| C | `NOCARRIER` is set and the virtio driver cache has `LINK_UP`. |
| D | A linkwatch event or worker is pending, virtio config work is pending, or a virtio config change is pending. Pending evidence excludes A. |
| E | Libvirt reports the link down. |
| none | The serial log has no carrier message for the interface or the last carrier message is `Gained carrier`. |
| unknown | The available evidence matches none of the preceding rules. The JSON includes a `reason`. |

The JSON includes the offsets used, a tail of up to 15 interface-related serial
lines, and any unavailable observations with their causes. A snapshot describes
the state at freeze time. For hit 7, class A leaves open which message caused
networkd to log the loss.
