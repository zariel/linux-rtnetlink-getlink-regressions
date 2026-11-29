# rtnl_getlink() reply-ordering and netns regressions (e896e5c0734b)

Standalone evidence and reproduction bundle for a kernel and
systemd-networkd regression found while testing a Kubernetes node
image. License: GPL-2.0, see `LICENSE` (the files carry SPDX GPL-2.0
identifiers).

## Summary

A process that subscribes to RTNLGRP_LINK and also sends RTM_GETLINK on
the same socket used to receive the reply before any later link
notification, because dispatch held RTNL across the whole doit,
including `rtnl_unicast()`. Commit e896e5c0734b made RTM_GETLINK
`RTNL_FLAG_DOIT_UNLOCKED` so the NAME_ONLY filter can skip RTNL. On the
default path `rtnl_getlink()` now takes RTNL itself, fills the reply,
calls `rtnl_unlock()`, and only then calls `rtnl_unicast()`. If the
thread is delayed in that window, another CPU can run linkwatch under
RTNL, which multicasts a newer RTM_NEWLINK to the same socket, so the
older reply is enqueued last. A subscriber that treats the last message
as current (systemd-networkd does, after RTM_SETLINK(IFF_UP)) ends up
with stale link state and stays wrong until a later link message
arrives. The same commit also moved the device lookup out of the RTNL
hold, so a full GETLINK racing a netns move can answer from the new
netns.

## Layout

- `reports/`: `results.md` (every cited result with kernel, host
  configuration, taint and run IDs), the review of the series
  (`patch-review.md`), provenance, and the hit 7 memory-dump analysis.
- `nlrace/`: reproducers, `c/nlrace.c` (no VM needed), a Go version
  in `go/`, and `go-netns/`, the Go version with the netns mode that
  reproduces the second bug. The Go tools have flags `-dev`, `-create`,
  `-toggle` (carrier or updown), `-flooders`, `-n`, `-duration` and
  `-json`; `go-netns/` adds `-mode` (getlink, dump or netns).
- `harness/`: Go module that boots fresh KVM guests under libvirt and
  detects the flap or lost-lease failure.
- `kernels/`: `configs/`, `patches/` (the amplifier patches; `fix.patch`,
  an earlier one-line fix used only by the diagnostic `fix` and `fixamp`
  build variants, superseded by the offered fix; and the offered fix under
  `patches/upstream/series/` as two fix patches plus a selftest patch,
  and under `patches/upstream/squashed/` as one fix patch plus the
  selftest), and `build.sh` to rebuild every
  variant from kernel.org.
- `tools/`: `fingerprint/` (guest-memory classifier, with tests) and
  `read_snapshot.py`.
- `evidence/`: the frozen hit 7 serial log and captures, `ci-console/`
  (a CI console excerpt), `netns/` (event-order check of the netns
  reproducer), `systemd-43928/` (a related reproducer loop, no
  change observed) and `test-host/` (run records and slot scripts
  behind `reports/results.md`). Domain names in the evidence are
  rendered as `{domain}` by the publish build.

## Reproducing

Use the published nlrace.c as `unshare -Urn ./nlrace -t 60 -f 2`. It
exits 1 on a violation, 0 when clean and 125 on a setup error, so it
works with `git bisect run`. Run it five times; any violation means
the kernel is affected. Outside a guest the rate can be about one per
minute or lower, so a single clean run proves nothing. `-f 4` is
weaker than `-f 2`: extra flooders let fresh replies mask a stale one.

1. Kernel-level, no VM (needs an affected kernel, 7.2 or later without
   the fix):

   ```sh
   cc -O2 -Wall -Wextra -pthread -o nlrace nlrace/c/nlrace.c
   unshare -Urn ./nlrace -t 60 -f 2     # exit 1 and violations on affected kernels
   ```

   `-f 0` only checks that the tool runs; it is a liveness check, not
   a control.

2. Guest harness (libvirt + KVM host; see `harness/README.md` for inputs):

   ```sh
   cd harness && go build -o "$STATE/repro" .
   "$STATE/repro" run --state "$STATE" --profile mini --kernel 7.3.4 --kernel-rpms "$RPMS" --count 12
   ```

3. Compare kernels: `kernels/build.sh base|amp|fix|v7.3.6|v7.4-rc4|mainline-good|mainline-bad`.

## Checks

```sh
(cd harness && go build ./... && go vet ./... && go test ./...)
(cd nlrace/go && go build ./... && go test ./...)
(cd nlrace/go-netns && go build ./... && go test ./...)
(cd tools/fingerprint && python3 -m unittest)   # hit 7 test needs HIT7_DIR and HIT7_MODULE_DEBUG
```
