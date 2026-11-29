# Test-host records

Small text records copied from the test host's work directory, kept
under the same relative paths (`state/runs/<run id>/`, `serial/`,
`serial-20vcpu/`, `probe/`, `arm-*.log`) below `records/`; the published
tree renders that directory as `records`. The records are verbatim,
except that host, product and tracker names are replaced when the tree
is published, and kernel release strings carry `-gl` in place of the
original local version tag. The slot and serial driver scripts under
`scripts/` are records of what ran, with names replaced at publish
time. The results they produced are listed in `reports/results.md`.

## Run IDs in `reports/results.md`

- **Own directory** under `state/runs/<run id>/` (with `run.json`,
  `report.json` and `report.md` where the host has them, and per-boot
  `serial.log` files under 1 MB): hit 7, the amplifier smoke and its
  base, the recovery probes, the pass 1 runs for series-base and
  series-merge and for patch 2 and patch 3 (the Go getlink run), the
  pass 2 getlink runs for series-base, v7.3.6, v7.4-rc4 and v6.18.65,
  the lone-guest runs for 00888feb6014, v7.4-rc4 (netns, nlrace.c),
  the eight nlrace.c v3 runs (`scripts/slot7.sh`, `slot7.log`,
  `serial-20vcpu/slot7.tsv`),
  the fix verification (nlrace.c) and the lockdep and KASAN run
  (nlrace.c), the first slot 6 amplifier hit, and the first run of the
  related reproducer loop.
- **Only as rows or logs**, in the `.tsv` and `.json` tables and the
  per-test logs under `serial/` and `serial-20vcpu/`: the remaining
  pass 1 and pass 2 tests (no-flood, netns, nlrace.c), the
  lone-guest `e896e5c0734b` runs (`slot2.tsv`), the Go getlink,
  no-flood and netns runs of the fix and its lockdep and KASAN build
  (`slot3*.log`), and the other three related-loop runs (`slot5.tsv`
  and its logs).
- **The selftest runs** (`scripts/slot4b.sh`): `serial-20vcpu/slot4b.tsv`,
  the `slot4b-*` logs and `.runs` files beside it, and the four run
  directories the table names.
- **The nlnetns.c runs** (`scripts/slot8b.sh`, `slot8c.sh`):
  `serial-20vcpu/slot8b.tsv`, `slot8c.tsv` and the `slot8*` logs. The
  first `slot8.sh` was stopped after its first guest; that guest's log
  is kept and `slot8.tsv` has only a header. In `slot8c.tsv` the
  violations cell of run 1 is blank because a kernel message shared
  the console line; the log shows 0 and exit 0.

## Not present

- VM saves (`*.save`, `memory.elf`), disk images (`*.qcow2`) and
  console logs over 1 MB, other than three kernel build logs in
  `serial-20vcpu/`.
- Results reported without a run ID or a record on the host, such as
  measurements on a distribution-kernel host and on a reviewer's
  machine, and source reading.
