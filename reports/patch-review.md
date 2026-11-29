# Review: "rtnetlink: RTNL avoidance in rtnl_getlink() and rtnl_dump_ifinfo()"

Read-only source review. Sources: `torvalds/linux` and `gregkh/linux` on GitHub
(commit patches through the API, files at tags through raw.githubusercontent.com).
Tags read: v6.18, v7.1, v7.2, v7.3.6, v7.4-rc4. Nothing was run.

## The series

Merge `aa064a614efc` (2026-05-27, in v7.2), cover letter
`20260525083542.1565964-1-edumazet@google.com`. It has five patches, so the
subject commit is 3/5; its `-4-` message-id suffix counts the cover letter.

| # | Commit | Subject |
| --- | --- | --- |
| pre | `b588019e85f4` (2026-05-13) | rtnetlink: add RTEXT_FILTER_NAME_ONLY support |
| 1/5 | `73a7c8fb2302` | rtnetlink: use nla_nest_end_safe() in rtnl_fill_prop_list() |
| 2/5 | `00888feb6014` | net: defer netdev_name_node_alt_flush() call to netdev_run_todo() |
| 3/5 | `e896e5c0734b` | rtnetlink: do not acquire RTNL in rtnl_getlink() with RTEXT_FILTER_NAME_ONLY |
| 4/5 | `6768c7c3d70f` | rtnetlink: do not assume RTNL is held in link_master_filtered() |
| 5/5 | `d628604f7ea7` | rtnetlink: add RTEXT_FILTER_NAME_ONLY support to rtnl_dump_ifinfo() |
| fix | `f3c496105472` (2026-06-05, in v7.2) | rtnetlink: use dev_isalive() in rtnl_getlink() (`Fixes: e896e5c0734b`) |
| later | `2e65372a2b64` (2026-10-06) | net: Rename dev_isalive() to netif_is_alive() |

Other commits to `net/core/rtnetlink.c` up to 2026-10-21 (`3b70edea393d`,
`ec636599b10a`, the per-netns RTNL work, `51e15308c6ae`, `f2109e90a5aa`) do not
change the getlink reply path.

`rtnl_getlink()` is identical at v7.2 and v7.3.6, and differs at v7.4-rc4 only
by the `dev_isalive` to `netif_is_alive` rename. The reply-after-unlock ordering
is unfixed at v7.4-rc4, and the commit list for `net/core/rtnetlink.c` on
torvalds master shows nothing newer than 2026-10-21 (`ebff14be20c3`).

## Known finding: confirmed, with two corrections

Confirmed from source at v7.2, v7.3.6 and v7.4-rc4, `net/core/rtnetlink.c:rtnl_getlink`:

```c
unlock:
	if (need_rtnl)
		rtnl_unlock();

	if (err < 0) {
		...
	} else {
		err = rtnl_unicast(nskb, net, NETLINK_CB(skb).portid);
	}
```

At v6.18 the handler has no `RTNL_FLAG_DOIT_UNLOCKED`, so `rtnetlink_rcv_msg`
holds `rtnl_lock()` around the whole doit including `rtnl_unicast()`. Link
notifications come from `netif_state_change()` to `rtmsg_ifinfo()` under RTNL,
so a reply and a notification were totally ordered on the socket.

Corrections:

1. The name-only path does not fill "under RCU". RCU covers only the lookup;
   the fill runs with a device reference (`netdev_hold`) and no lock, apart
   from an inner `rcu_read_lock()` around the alt-name list.
2. `linkwatch_sync_dev()` runs before the fill, so any carrier event already
   pending is flushed and notified in order. The stale case needs
   `netif_carrier_on()` to fire after the fill; its linkwatch work then takes
   RTNL as soon as getlink drops it. The mutex hands off to the waiting
   worker, which is why the window is hit at a measurable rate without an
   amplifier.

## Findings

### F1. Full GETLINK can dump a device that has left the target netns (new)

- Evidence, v7.2 / v7.3.6 / v7.4-rc4 `rtnl_getlink`: the lookup is
  `dev_get_by_index_rcu(tgt_net, ...)` or `rtnl_dev_get_rcu(tgt_net, tb)`
  under RCU, then `rtnl_lock()`, then only

  ```c
  if (!netif_is_alive(dev)) {	/* dev_isalive() at v7.2, v7.3.6 */
  	err = -ENODEV;
  ```

  A netns move does not change `reg_state`. `net/core/dev.c:__dev_change_net_namespace`
  at v7.4-rc4 says so: "Note that dev->reg_state stays at NETREG_REGISTERED."
  Nothing rechecks `dev_net(dev) == tgt_net` after taking RTNL.
- Effect: a getlink that looks the device up just before `unlist_netdevice()`
  blocks on RTNL for the whole move (which includes `synchronize_net()` and
  `rcu_barrier()`), then fills a full reply for a device now in another netns:
  its new ifindex, new name, addresses, stats and link-netnsid values computed
  against the requester's netns. Whenever a getlink overlaps a move this is the
  likely outcome, not a rare interleaving. Before the series the lookup and the
  fill shared one RTNL hold, so the answer was the device or -ENODEV.
- Test: needs two namespaces, which the tool does not have today. Flood
  GETLINK by ifindex (and by name) in netns A while moving a dummy between A
  and B. Count successful replies whose `ifi_index` or `IFLA_IFNAME` differs
  from the request, or that arrive after the `RTM_DELLINK` for the move.
  Expect zero on 6.18.60.
- Fix: after `rtnl_lock()`, return -ENODEV when `!net_eq(dev_net(dev), tgt_net)`.

### F2. Name-only replies mix fields from different moments (new, by design)

- Severity: low. Confirmed from source.
- Evidence, v7.4-rc4 `rtnl_fill_ifinfo` head, run with no lock for name-only:

  ```c
  ifm->ifi_type = READ_ONCE(dev->type);
  ifm->ifi_index = READ_ONCE(dev->ifindex);
  ifm->ifi_flags = netif_get_flags(dev);
  ...
  netdev_copy_name(dev, devname);
  ```

  Each read is individually safe: `netdev_copy_name` uses the
  `netdev_rename_lock` seqlock, `netif_get_flags` uses `READ_ONCE`, the
  alt-name list is RCU. They are not atomic as a set.
- Mixed results that can occur:
  - Netns move: `__dev_change_net_namespace` does `dev->ifindex = new_ifindex;`
    and renames later under the seqlock, so a reply can pair the new ifindex
    with the old name. The store is a plain write against a `READ_ONCE`
    reader (missing `WRITE_ONCE`; a KCSAN report rather than a functional bug).
    The F1 problem also applies here with no check at all.
  - Rename: the name is self-consistent, but can differ from the name the
    request looked up, and from the alt-name list snapshot.
  - `ifi_flags` carries IFF_UP, IFF_RUNNING and IFF_LOWER_UP with no
    `linkwatch_sync_dev()`. The name-only path skips the sync whose comment
    explains why it exists, so IFF_LOWER_UP can be reported before linkwatch
    has run.
- Not affected: operstate, master and upper links, qdisc, XDP and VF info are
  all after `goto end` and still sit behind `ASSERT_RTNL()`.
- Test: flood GETLINK with `IFLA_EXT_MASK = 1 << 8` while toggling carrier;
  compare `ifi_flags & IFF_LOWER_UP` in replies against the notification
  stream. Expect a higher stale rate than the full path, and
  no `IFLA_OPERSTATE`.

### F3. Name-only requests see devices that are not fully registered or already unlisted (new)

- Severity: low. Confirmed from source.
- Evidence: `net/core/dev.c:register_netdevice` at v7.4-rc4 calls
  `list_netdevice(dev)` before `call_netdevice_notifiers(NETDEV_REGISTER, dev)`
  and before `rtmsg_ifinfo(RTM_NEWLINK, ...)`; on notifier failure it calls
  `unregister_netdevice_queue()`. RTNL used to hide this interval. A name-only
  doit or dump can now return a device before its RTM_NEWLINK, including one
  whose registration is then rolled back.
- The `netif_is_alive()` check added by `f3c496105472` is inside
  `if (need_rtnl)`, so a name-only request holding a reference can also get a
  successful reply for a device in NETREG_UNREGISTERING or later.
- Test: flood name-only GETLINK by name while creating and deleting the dummy;
  count replies received before the RTM_NEWLINK notification for that ifindex
  and after its RTM_DELLINK.

### F4. Name-only dumps lose the first-pass consistency guarantee (new)

- Severity: low. Confirmed from source.
- Evidence, v7.4-rc4 `rtnl_dump_ifinfo`: the walk runs under `rcu_read_lock()`
  and only afterwards does `cb->seq = READ_ONCE(tgt_net->dev_base_seq);`.
  A change during a pass is folded into that pass's `seq`, so
  `nl_dump_check_consistent()` flags it only if an earlier pass exists. A dump
  that fits in one skb can miss or duplicate a device with no
  NLM_F_DUMP_INTR. Under RTNL a pass was atomic.

### F5. Attribute changes visible to userspace

- Severity: low. Confirmed from source (`b588019e85f4`, in v7.2).
- For every RTM_NEWLINK message, replies and notifications alike,
  `IFLA_PROP_LIST` moved from near the end to directly after `IFLA_IFNAME`,
  and `IFLA_TARGET_NETNSID` moved from before `IFLA_IFNAME` to after the
  prop list. Order is not ABI, but a parser that assumed it would notice.
- With name-only, `IFLA_TARGET_NETNSID` is omitted even when the request set
  it, because the `goto end` precedes it.
- Bit 8 of `IFLA_EXT_MASK` was ignored before v7.2. Any caller that set it by
  accident now gets a reply with only the header, name and alt-names.
- Patch 1/5 makes an oversized alt-name nest return -EMSGSIZE instead of a
  corrupt nest. The doit retries under RTNL
  (`/* Some altnames were added, retry with RTNL. */`); the retry is bounded
  and still name-only.
- Error codes: `f3c496105472` returns -ENODEV for a dying device in the RTNL
  path, the same code the old RTNL-held lookup gave. No new error codes found.

### F6. Lifetime: no problem found

- Confirmed from source at v7.4-rc4. `netdev_hold()` under RCU after an RCU
  lookup is the `dev_get_by_name()` pattern; `unregister_netdevice_many_notify`
  calls `synchronize_net()` after `unlist_netdevice()`. Patch 2/5 moves
  `netdev_name_node_alt_flush()` and `netdev_name_node_free(dev->name_node)`
  into `netdev_run_todo()` after `netdev_wait_allrefs_any()`, so the name-node
  anchor outlives every reference holder. Alt-name deletion uses
  `list_del_rcu` plus `call_rcu`. The name-only dump holds no reference but
  stays inside one RCU section. The `netdev_put(dev, ...)` on the -EINVAL and
  -ENODEV paths runs with `dev == NULL`, which is a no-op.

## Answers to the review questions

### 1. Other ordering hazards

The series changes one message type only. `RTM_GETLINK` gains
`RTNL_FLAG_DOIT_UNLOCKED` (3/5) and `RTNL_FLAG_DUMP_UNLOCKED` (5/5). No
getaddr, getroute or getneigh handler is touched.

Dump replies were never ordered against notifications, including on 6.18.60:
`net/netlink/af_netlink.c:netlink_dump` calls `cb->dump()` and then
`__netlink_sendskb()`, and `rtnl_dumpit` drops RTNL when `dumpit` returns.
This is true at v6.18 and v7.4-rc4. So the regression is specific to the doit
reply. A dump-mode run of the race tool on 6.18.60 should show stale dump
replies and is a useful control.

Doit GET handlers that already had the reply-after-unlock shape, from the
handler tables (flag confirmed; handler bodies not read individually, so
"can be overtaken" is inferred from the flag):

| Handler | File | Unlocked since |
| --- | --- | --- |
| `neigh_get` (RTM_GETNEIGH) | net/core/neighbour.c | v6.18 or earlier |
| `inet_rtm_getroute` | net/ipv4/route.c | v6.18 or earlier |
| `inet6_rtm_getroute` | net/ipv6/route.c | v6.18 or earlier |
| `inet6_rtm_getaddr` | net/ipv6/addrconf.c | v6.18 or earlier |
| `inet_netconf_get_devconf`, `inet6_netconf_get_devconf` | net/ipv4/devinet.c, net/ipv6/addrconf.c | v6.18 or earlier |
| `rtnl_net_getid` (RTM_GETNSID) | net/core/net_namespace.c | v6.18 or earlier |
| `ip6addrlbl_get`, `tc_get_tfilter` | net/ipv6/addrlabel.c, net/sched/cls_api.c | v6.18 or earlier |
| `ipmr_rtm_getroute`, mpls getroute and getnetconf, RTM_GETNEIGHTBL | net/ipv4/ipmr.c, net/mpls/af_mpls.c, net/core/neighbour.c | between v6.18 and v7.1 |
| `rtnl_getlink` | net/core/rtnetlink.c | v7.2 (this series) |
| `ip6mr_rtm_getroute` | net/ipv6/ip6mr.c | between v7.1 and v7.4-rc4 |

IPv4 `RTM_GETADDR` has no doit, only a dump. `rtm_get_nexthop` and
`RTM_GETRULE` are not flagged unlocked at v7.4-rc4. The list comes from a
GitHub code search for `RTNL_FLAG_DOIT_UNLOCKED` on the default branch (14
files), so a handler registered some other way could be missing.

### 2. Data consistency without RTNL

See F2, F3 and F6. Only the header fields, the name and the alt-name list are
read unlocked. The one missing annotation found is the plain
`dev->ifindex = new_ifindex` store in `__dev_change_net_namespace`.

### 3. Request types reaching the unlocked path

None. `need_rtnl = !(ext_filter_mask & RTEXT_FILTER_NAME_ONLY)` in
`rtnl_getlink` and `rtnl_dump_ifinfo`, the early return in `if_nlmsg_size`,
and the `goto end` in `rtnl_fill_ifinfo` all test the same bit, and
`ASSERT_RTNL()` follows the `goto end`. Any other mask bits combined with
name-only are silently ignored. A non-strict dump whose header fails to parse
jumps to `walk_entries` with `ext_filter_mask == 0`, which takes RTNL.

### 4. Netns and alt-names

- The lookup itself cannot return a device from another netns: the name and
  index tables are per netns, and both rename and netns move put
  `synchronize_net()` between unhashing and rehashing.
- After the lookup the device can move or be renamed before the fill. That is
  F1 for full requests and F2 for name-only.
- `rtnl_dev_get_rcu` copies `IFLA_IFNAME` with `IFNAMSIZ` and `IFLA_ALT_IFNAME`
  with `ALTIFNAMSIZ`, and prefers `IFLA_IFNAME`, matching `rtnl_dev_get`.
- During a rename the device is in neither name bucket across
  `dev_change_name`'s `synchronize_net()`. A lookup by either primary name
  returns -ENODEV in that window. This is linearisable (old name gone, new
  name not yet visible) and alt-names keep resolving, so not a defect, but
  callers used to block on RTNL and then see the new name.

### 5. Fix options

**(a) Send the reply before releasing RTNL.** For the `need_rtnl` path only,
move `rtnl_unicast()` above `rtnl_unlock()`. This restores the v6.18 ordering
exactly, costs nothing against the pre-series baseline, and keeps the whole
performance gain, which is in the name-only path. `rtnl_unicast()` is
non-blocking and ran under RTNL until v7.2. The name-only path stays
unordered; its reply carries no state except `ifi_flags`, which is worth
stating in the commit message. A few lines, `Fixes: e896e5c0734b`, stable for
7.2.y and 7.3.y. The F1 netns recheck fits in the same place.

**(b) Per-socket ordering.** Nothing exists to build on; it would need a
generation on every link message or a per-socket queue discipline. It is new
uAPI or new hot-path cost for a problem (a) removes.

**(c) Revert.** Patches 3/5 and 5/5 plus `f3c496105472` would have to go, and
the `netif_is_alive` rename conflicts from v7.4-rc. It discards the name-only
gain for no benefit over (a). Unlikely unless (a) is shown insufficient.

**(d) networkd mitigation.** Needed anyway for kernels already shipped.
- No link message carries a generation number, so there is no general
  comparison.
- For carrier specifically: `IFLA_CARRIER_CHANGES`, `IFLA_CARRIER_UP_COUNT`
  and `IFLA_CARRIER_DOWN_COUNT` are in both replies and notifications, and
  `net/sched/sch_generic.c:netif_carrier_on` increments
  `carrier_up_count` before `linkwatch_fire_event()`. A reply whose counters
  are lower than the last notification for that ifindex is stale. This covers
  carrier only, not administrative flags, operstate set from userspace,
  master or MTU.
- General rule that needs no kernel help: if any RTM_NEWLINK or RTM_DELLINK
  notification for the ifindex was received between sending the GETLINK and
  receiving its reply, discard the reply and query again, until one request
  completes with no notification in between. networkd v261
  (`src/network/networkd-link.c:link_call_getlink`, GETLINK by ifindex, full
  mask) applies the reply directly through `link_getlink_handler_internal`
  and does not read the carrier counters in that file.

**Most likely accepted upstream:** (a). It is a strict regression fix that
leaves the series' purpose intact. (d) is the complement for 7.2.y and 7.3.y
users until stable picks (a) up.

### 6. Missed regressions

F1, F3, F4 and F5 above. The highest-value one to report alongside the
ordering bug is F1, since it is a correctness change in the full
(non-name-only) path that every existing caller uses.

## Tests with the race tool

| Target | Variation | Expect on 7.2+ | Expect on 6.18.60 |
| --- | --- | --- | --- |
| Known finding | as today | stale final replies | none |
| Dump control | NLM_F_DUMP instead of doit | stale | stale |
| F2 | `IFLA_EXT_MASK = 0x100`, compare IFF_LOWER_UP | stale, higher rate | bit ignored, full reply, none |
| F3 | name-only by name while add/del dummy | replies before RTM_NEWLINK or after RTM_DELLINK | none |
| F1 | second netns, move dummy while flooding | replies with foreign ifindex or name | none |
| F5 retry | add/del alt-names during name-only flood | no errors, no WARN in dmesg | n/a |
| Fix (a) | patched kernel, as today plus amplifier moved before unlock | none | n/a |

## Not verified

- lore.kernel.org and patchwork were not read, so review discussion on the
  list, and any fix posted to netdev but not yet in torvalds master, are
  unknown.
- 7.2.11, 7.3.3, 7.3.4 and 7.3.5 were not read individually; v7.2 and v7.3.6
  bracket them with an identical `rtnl_getlink`.
- The bodies of the pre-existing unlocked handlers in question 1.
- systemd v262, and networkd files other than `networkd-link.c` and
  `networkd-setlink.c` at v261.
- No finding here was reproduced.
