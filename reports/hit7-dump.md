# Hit 7 frozen-guest dump analysis (Codex astra, read-only)

Run 20261126T202437Z-e5ceaa465d36, iteration 7, kernel 7.3.4-300.fc45.x86_64, systemd 262.1-1.fc45, vhost on, 1 queue pair, nested host. Dump read offline from the hit's memory.elf; the frozen guest was untouched.

**Observed. The guest kernel had carrier at freeze.** On `enp1s0`, `__LINK_STATE_NOCARRIER=0`, `operstate=6` (`UP`), and the driver’s cached `vi->status=0x1` (`LINK_UP`). Both linkwatch lists were empty. Libvirt reported the same MAC up, and the host tap was forwarding. The frozen state therefore rules out both a persistent guest carrier loss and a disagreement between the driver cache and the netdev carrier bit.

**Inferred. The one counted down transition is accounted for by probe.** This Fedora driver registers the netdev, calls `netif_carrier_off()`, then arranges to read device status when the interface opens. That sequence accounts for `carrier_down_count=1`, `carrier_up_count=1`, and carrier up at freeze. A subsequent effective off/on cycle on this registered netdev would have added another count in each direction. Networkd did log gain at `9.787287` and loss at `9.797893`, **10.606 ms apart**, but its loss message cannot be assigned to a second counted kernel carrier transition. [Serial log](dump/serial.log:153) · [Fedora probe source](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:7047) · [Carrier counter implementation](dump-analysis/linux-7.3.4-300.fc45.x86_64/net/sched/sch_generic.c:639)

### Frozen guest values

These are observations from run `20261126T202437Z-e5ceaa465d36`, iteration `7`, Fedora `7.3.4-300.fc45.x86_64`, systemd `262.1-1.fc45`, vhost on, one RX/TX queue pair. Offsets below are **decimal bytes** from the named object. I used `pahole` on the supplied vmlinux BTF and on the exact `virtio_net.ko.debug` DWARF extracted from the supplied RPM. [Hit record](dump/hit-captures/hit.json) · [Reproducible dump reader](dump-analysis/read_snapshot.py)

| `net_device` field | Offset | Raw value and interpretation |
|---|---:|---|
| `name`, `ifindex`, `mtu` | 288, 224, 56 | `enp1s0` followed by ten NULs, `2`, `1500` |
| `dev_addr` | 1168 | `0xffff8d32d06b4aa8` → `{mac}`, matching the monitor |
| `state` | 168 | `0x3` → START **1**, PRESENT **1**, NOCARRIER **0**, LINKWATCH_PENDING **0**, DORMANT **0** |
| `flags`, `gflags` | 176, 480 | `0x1003`, `0x0`. Stored IFF_UP **1**, IFF_RUNNING **0**, IFF_LOWER_UP **0**. **Derived** `netif_get_flags()` at freeze gives `0x11043`, with UP, RUNNING and LOWER_UP all set. This is how an ordinary fresh `RTM_GETLINK` would report the interface. |
| `operstate`, `link_mode` | 792, 796 | `6` (`IF_OPER_UP`), `0` (`IF_LINK_MODE_DEFAULT`) |
| `carrier_up_count`, `carrier_down_count` | 744, 748 | `1`, `1`, both `atomic_t` members of `net_device` |
| `reg_state`, `proto_down` | 1512, 2512 | `1` (`NETREG_REGISTERED`), `0` |
| `link_watch_list.next`, `.prev` | 1496, 1504 | Both `0xffff8d32c21185d8`, the address of this device’s own list head. Empty. |

**Address validation.** The physical name scan found one candidate matching both ifindex and MTU, at guest PA `0x02118000`. I walked four-level guest page tables from vCPU 0’s QEMU note (`CR3=0x0a3ff000`, `CR4=0x6f0`), identified the kernel slide `+0x0c800000` by matching `linux_banner`, and read `page_offset_base=0xffff8d32c0000000`. The resulting netdev VA `0xffff8d32c2118000` walked back to the scanned PA. Its private area starts at `+2816`, VA `0xffff8d32c2118b00`. Both `vi->dev` and `vdev->priv` pointed back to the expected objects. [QEMU CPU-note format](https://raw.githubusercontent.com/qemu/qemu/master/target/i386/arch_dump.c) · [Kernel flag export](dump-analysis/linux-7.3.4-300.fc45.x86_64/net/core/dev.c:9803)

| Driver or virtio field | Offset | Raw value and interpretation |
|---|---:|---|
| `vi->vdev`, `vi->dev` | 0, 16 | `0xffff8d32c1b49800`, `0xffff8d32c2118000` |
| `vi->status` | 40 | `0x1`. LINK_UP set. ANNOUNCE is clear in the cache because the worker masks it out before assigning `vi->status`. The cache cannot establish whether the device previously requested an announcement. |
| `vi->max_queue_pairs`, `curr_queue_pairs`, `xdp_queue_pairs`, `xdp_enabled` | 44, 46, 48, 50 | `1`, `1`, `0`, `0`. `rq[0].xdp_prog` at RX queue `+520` was NULL. |
| `vi->config_work.data`, `.entry`, `.func` | 112, 120/128, 136 | `0xc00000`, pending bit **0**. Both entry pointers equal the entry itself, `0xffff8d32c2118b78`. Function pointer `0xffffffffc071cb70`. This establishes that the work was unqueued. |
| `vdev->config_core_enabled`, `config_driver_disabled`, `config_change_pending`, `config_lock` | 5, 6, 7, 8 | `1`, `0`, `0`, `0`. Config notifications enabled, no deferred change, lock unlocked. These are the actual enable fields in this build. |
| `vdev->failed`, `id.device`, `id.vendor`, `priv` | 4, 808, 812, 872 | `0`, `1`, `0x1af4`, `0xffff8d32c2118b00` |
| Negotiated features | 856, 864 | `0x1c0010130afffa7`, `0x1e`. `VIRTIO_NET_F_STATUS` was negotiated. |
| Transport `device_status`, including DRIVER_OK | modern common config `+20` | **Unavailable.** There is no `vdev->status` RAM member. The actual register maps to guest PA `0xfea00014`, outside both captured `PT_LOAD` segments. The live net-config status register likewise maps outside the dump at `0xfea02006`. |
| RX refill | RX virtqueue `+44` | `num_free=14` of `256`. This build prefills on open and retries refill through NAPI. Its `virtnet_info` has no refill-work or refill-enabled field to inspect. |

All three virtqueues had `layout=0` (split), `broken=0` and `reset=0`. I followed the vdev queue list and cross-checked the RX, TX and control pointers against the driver. Ring size is at virtqueue `+104`, the avail and used pointers at `+120/+128`, and each ring’s `idx` at the pointed-to address `+2`. `last_used_idx` is at `+92`, `broken` at `+66`, and `reset` at `+52`.

| Queue | Size | `avail.idx` | `used.idx` | Driver `last_used_idx` | Free |
|---|---:|---:|---:|---:|---:|
| `input.0` | 256 | 256 | 14 | 14 | 14 |
| `output.0` | 256 | 2 | 2 | 2 | 256 |
| `control` | 64 | 15 | 15 | 15 | 64 |

### Linkwatch and host evidence

| Observation | Address or source | Raw value |
|---|---|---|
| `lweventlist.next`, `.prev` | VA `0xffffffff909fbb80`, `+0/+8` | Both `0xffffffff909fbb80`. Global list empty. |
| `linkwatch_flags` | VA `0xffffffff91802948` | `0x0` |
| `linkwatch_nextevent`, `jiffies_64` | VAs `0xffffffff91802940`, `0xffffffff90607a00` | `0xfffb95c2`, `0xfffb923a`. The next-event threshold was 904 ticks ahead. It is a rate-limit timestamp and can be in the future with an empty list. |
| `linkwatch_work.work.data` | VA `0xffffffff909fbba0` | `0x1400000`, pending bit **0** |
| Networkd’s route-netlink socket | PID `513` → fd `6`, `NETLINK_ROUTE`, port ID `1` | Kernel receive queue length `0`, socket drops `0`. There was no unread datagram on that socket from which to recover the loss message. |
| Libvirt and QEMU | `domif-getlink`, `info network`, qtree | `{mac} up`. `net0` was connected to TAP `hostnet0`, fd `51`. Qtree’s `status=true` is the status-reporting feature. It printed no live `link_down` value. |
| Host tap and bridge | `vnet0`, `virbgl3529` | `UP,LOWER_UP`, bridge port `forwarding`. The saved DHCP lease listing was empty. |

[Linkwatch scheduling](dump-analysis/linux-7.3.4-300.fc45.x86_64/net/core/link_watch.c:203) · [Libvirt link](dump/hit-captures/domif-getlink.txt) · [QEMU network](dump/hit-captures/qemu-network.txt) · [Qtree](dump/hit-captures/qemu-qtree.txt:413) · [Tap state](dump/hit-captures/tap-ip.txt)

### Which paths fit

The exact Fedora driver has **three direct `netif_carrier_off()` call sites**. The source behavior below is observed in that build. Its attribution to this boot is inferred.

| Path | Source behavior and fit to the dump |
|---|---|
| `virtnet_probe` → `virtnet_open` → config work | Probe registers the device, disables driver config notifications, sets carrier off, and requests a config change. Open enables notifications and can assert carrier from an already-up cache. The config worker reads device status and asserts carrier on a change to up. This accounts for the entire `1 down / 1 up` history and final cache `1`. [Probe](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:7120) · [Open](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:3182) |
| `virtnet_config_changed_work` reporting down | On a changed status it writes `vi->status=0` before calling carrier-off. A sustained down report would leave cache `0` and NOCARRIER set. A later recovery after an effective down would add another up count. Neither fits. [Config worker](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:6280) |
| `ndo_stop` / `virtnet_close` | Close disables config notifications, cancels config work, and calls carrier-off while retaining the cache. This path **can** produce cache `1` with carrier off. The frozen device instead has notifications enabled, START set and carrier on. An effective close/reopen after gain would also require another counted cycle. [Close](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:3805) |
| Guest freeze/restore, detach/attach, resets | `virtnet_freeze_down` closes a running device before detaching it. Restore rebuilds queues, opens and attaches. Detach/attach themselves change PRESENT and TX queue state. The host’s `virsh suspend` paused the vCPUs. The guest still had PRESENT set and three intact queues, with every queue reset flag clear. Queue reset and teardown supply no additional direct driver carrier-off site. [Freeze/restore](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:5731) · [Detach/attach](dump-analysis/linux-7.3.4-300.fc45.x86_64/net/core/dev.c:3530) |
| Linkwatch, `dev_activate` / `dev_deactivate`, XDP | Linkwatch reads carrier, applies operstate policy, activates or deactivates qdiscs, and publishes state. Those operations do not set NOCARRIER. `virtnet_xdp_set` pauses and resumes queues without calling carrier-off. XDP was disabled at freeze. [Linkwatch](dump-analysis/linux-7.3.4-300.fc45.x86_64/net/core/link_watch.c:166) · [XDP](dump-analysis/linux-7.3.4-300.fc45.x86_64/drivers/net/virtio_net.c:6023) |

**Remaining anomaly, observed.** Networkd reported `enp1s0 → eth0 → enp1s0` shortly before configuration and subsequently logged loss even though the frozen kernel, driver and host agreed on up. The pause bounds what this run establishes about later DHCP or recovery. [Serial sequence](dump/serial.log:148)

**Speculative.** An older link snapshot processed during startup or rename could explain networkd’s view. The dump cannot identify the consumed message or establish a networkd defect. The narrowest discriminating capture is the ordered `RTM_NEWLINK` notifications **and** `RTM_GETLINK` replies as networkd processes them for ifindex `2`, recording sequence, interface name, `ifi_flags`, `IFLA_OPERSTATE` and `IFLA_CARRIER`. That would identify the input responsible for the loss decision. A regression should verify that after rename and bring-up, networkd converges on carrier up and proceeds to DHCP while the kernel carrier counters remain at their initial `1/1`.

