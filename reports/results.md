# Results cited by the reports

Evidence classes. Vanilla kernel.org builds with taint 0 are report
evidence. Modified diagnostic kernels and distribution kernels are
supporting evidence only. Kernels are x86_64, built with gcc 16.2.0
(see the "Linux version" lines in evidence/).

Host configurations:

- H1: nested KVM guests on a 12 vCPU L1 host, L1 mitigations on. Five
  concurrent guests per kernel (2 vCPU, 1 GiB each), no build running.
- H2: nested KVM guests on a 20 vCPU L1 host, L1 6.18.64 with
  mitigations=off. Pass 2 ran five concurrent guests per kernel and no
  build; the "lone guest" rows ran one guest at a time.

Hardware: guests (L2) ran under QEMU/KVM with virtio-net on a Linux
6.18.64 host (L1), itself a KVM guest (cpu=host, nested virtualisation)
on an AMD EPYC 7302P (16C/32T) with ECC memory and power-loss-protected
SSDs, running Proxmox VE's 7.0.14 kernel (L0). H1 gave L1 12 vCPUs with
default mitigations; H2 gave it 20 vCPUs with mitigations=off. The
bare-metal rows used an Intel Core i5-13600K (20 threads) on a
distribution 7.3.5 kernel.

Three nlrace.c binaries produced the nlrace.c rows, and each row names
its own: "old binary" (or "old") is the first nlrace.c, run at its
default of two flooders (`-f 2`); "v2" is the revision published before
the sanitizer review; "v3" is the published nlrace.c. v3 differs from
v2 in thread safety only: an atomic flag in place of an unlocked read, a
flooder that does not send once the round's flooding has stopped, no
memcpy() from a null pointer, and threads joined at exit. The oracle is
unchanged, and v3 repeats every v2 verdict below. Go rows are the Go
reproducer (getlink mode: RTM_GETLINK flood against a carrier toggle;
netns mode: full GETLINK by name against a netns move of a dummy
device; dump mode: a dump instead of a GETLINK).

## Vanilla kernels, taint 0 (report evidence)

| Kernel | Host | Test | Result | Run IDs |
| --- | --- | --- | --- | --- |
| series-base 2bcf59eefb9f | H1 | Go getlink 30,000; no-flood 10,000; netns 5,000; nlrace.c old x5 at 60 s | 0; 0; 0; 0 in every run | 20261126T225912Z-8c70119f930a, 20261126T225912Z-fd7718d5f68b, 20261126T225912Z-872f2881ae44, 20261126T225912Z-f7ece7b93bbd |
| series-merge aa064a614efc | H1 | same | 3/30,000; 0/10,000; 9/5,000; 25 to 38 per run | 20261126T231204Z-39305d371b73, 20261126T231204Z-072d2c9c70a3, 20261126T231204Z-2322940133f5, 20261126T231204Z-363cf5f7b2ae |
| patch 2 00888feb6014 | H1 | same | 0; 0; 0; 0 in every run | 20261126T234459Z-126913b76f3d, 20261126T234459Z-9be28106f2dd, 20261126T234459Z-c8421192c7dc, 20261126T234459Z-3a4b6c91ff47 |
| patch 3 e896e5c0734b | H1 | same | 4/30,000; 0/10,000; 6/5,000; 27 to 40 per run | 20261126T235755Z-fe15e0591b1b, 20261126T235755Z-c3640db2aed7, 20261126T235755Z-33009b1202e4, 20261126T235755Z-b131e13dfd52 |
| series-base 2bcf59eefb9f | H2 | same | 0; 0; 0; 0 in every run | 20261127T001506Z-8d33ddccf1cc, 20261127T001506Z-4ad6825a465c, 20261127T001506Z-8511265ef02e, 20261127T001506Z-74ab3907fdc7 |
| v7.3.6 | H2 | same | 1/30,000; 0/10,000; 6/5,000; 13 to 20 per run | 20261127T003306Z-121fc4816fd4, 20261127T003306Z-c371b254170e, 20261127T003306Z-14510de46e45, 20261127T003306Z-7a40846baa9b |
| v7.4-rc4 | H2 | same | 3/30,000; 0/10,000; 3/5,000; 13 to 27 per run | 20261127T005101Z-fde7ef6d9c06, 20261127T005101Z-9043b9c6f80f, 20261127T005101Z-faecc636982e, 20261127T005101Z-20da61788aac |
| v6.18.65 LTS | H2 | same | 0; 0; 0; 0 in every run | 20261127T010749Z-81037f383452, 20261127T010749Z-f0bb46016105, 20261127T010749Z-1063f216da75, 20261127T010749Z-aae82e688cef |
| 00888feb6014 | H2, lone guest | nlrace.c v2 `-t 60 -f 2` x5 | 0 in every run (2.10M to 2.35M rounds), exit 0 | 20261127T012056Z-0d233ea587a2 |
| e896e5c0734b | H2, lone guest | nlrace.c v2 `-t 60 -f 2` x5 | 16, 24, 22, 21, 25 (1.80M to 2.03M rounds), exit 1 | 20261127T012601Z-88fed6784e6b |
| e896e5c0734b | H2, lone guest | nlrace.c v2 `-t 60 -f 4` x5 | 1, 0, 1, 3, 0 (0.78M to 0.91M rounds) | 20261127T013106Z-e461e7667355 |
| v7.4-rc4 | H2, lone guest | nlrace.c v2 `-t 60 -f 2` x5 | 14, 18, 19, 21, 15 (1.87M to 1.97M rounds) | 20261127T024828Z-c7719957ce97 |
| v7.4-rc4 | H2, lone guest | Go netns 20,000 | 47 | 20261127T013928Z-8f994422aa2a |
| 00888feb6014 | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 0 in every run (2.06M to 2.47M rounds), exit 0 | 20261127T105050Z-a9a0e88de985 |
| e896e5c0734b | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 20, 25, 26, 31, 29 (1.85M to 1.90M rounds), exit 1 | 20261127T104545Z-411fa04d75ce |
| v6.18.65 LTS | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 0 in every run (1.84M to 1.90M rounds), exit 0 | 20261127T110100Z-875deaa219f6 |
| v7.3.6 | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 21, 14, 28, 15, 12 (1.88M to 2.07M rounds), exit 1 | 20261127T105555Z-9cd68bc1c00a |
| v7.4-rc4 | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 15, 14, 8, 20, 19 (1.80M to 2.02M rounds), exit 1 | 20261127T103535Z-145da4d3c01f |
| v7.4-rc4 plus the two-patch fix | H2, lone guest | nlrace.c v3 `-t 60 -f 2` x5 | 0 in every run (1.79M to 1.94M rounds), exit 0 | 20261127T104040Z-10afa8851b07 |
| v7.4-rc4; v7.4-rc4 plus the two-patch fix | H2, lone guest | nlrace.c v3 built static with UBSan (`-fno-sanitize-recover`), `-t 30 -f 2` x1 | 14 (0.96M rounds), exit 1; 0 (0.98M rounds), exit 0; no UBSan report | 20261127T110606Z-ff4ada357af0, 20261127T110640Z-715a9c4ee8d2 |
| v7.4-rc4 plus the two-patch fix | H2, lone guest | nlrace.c v2 `-t 60 -f 2` x5; Go getlink 30,000; no-flood 10,000; netns 20,000 | 0 in every run; 0; 0; 0 | 20261127T014645Z-d731995d810f, 20261127T015151Z-ef9f92ec0832, 20261127T020418Z-84402d418f9e, 20261127T020947Z-f24540ffda61 |
| v7.4-rc4 plus the fix, lockdep and KASAN | H2, lone guest | same four tests | 0 violations; no lock-order, KASAN, RCU or might-sleep report | 20261127T021815Z-39e59fccb263, 20261127T022323Z-36a60ca91aa6, 20261127T023709Z-88933c09dbda, 20261127T024250Z-22af777afd74 |
| 00888feb6014, e896e5c0734b, v7.4-rc4, v7.4-rc4 plus the fix | H2, lone guest | deterministic selftest for the netns finding, 20 runs each | 20 pass; 20 fail; 20 fail; 20 pass; 0 skips | 20261127T025931Z-c5bc33a2d855, 20261127T030515Z-aabb741a1343, 20261127T030956Z-c1d302cea1f3, 20261127T031433Z-18d71524fc01 |
| 00888feb6014; e896e5c0734b; v7.3.6; v7.4-rc4 | H2, four concurrent guests | nlnetns.c `-t 30 -f 4` x5 | 0 in every run, exit 0; 5,773 to 6,845, exit 1; 6,174 to 6,833, exit 1; 6,014 to 6,851, exit 1 | 20261129T180254Z-ca366cf0823a, 20261129T180254Z-9c275de7e4c3, 20261129T180254Z-277162c6877c, 20261129T180254Z-60782db7e3ef |
| v7.4-rc4 plus the two-patch fix; 00888feb6014 | H2, lone guest | nlnetns.c `-t 30 -f 4` x5 | 0 in every run, exit 0; 0 in every run, exit 0 | 20261129T180533Z-c0e444a101a5, 20261129T180015Z-7cc0651ad7e5 |

Taint was 0 before and at the end of each selftest guest.
Taint was 0 before and at the end of every guest listed above. Dump
mode (not an ordering bug, since dumps were never ordered): series-base
2,093/5,000 on H1 and 1,659/5,000 on v6.18.65.

## Modified diagnostic kernels (supporting)

| Kernel | Host | Test | Result | Taint | Run IDs |
| --- | --- | --- | --- | --- | --- |
| kernel.org 7.3.4, Fedora config, plus a 50 ms delay between rtnl_unlock() and rtnl_unicast() | Nested guest, Fedora userspace, networkd 262.1 | 20 boots, networkd | 4 persistent hits (gain, loss, IPv6LL, no lease) | not recorded | 20261126T220045Z-a5760593625f |
| same source, unmodified | same | 20 boots | 0 | not recorded | 20261126T220045Z-e4e579fc365d |
| v7.3.6 plus the delay | H2, stock Ubuntu 24.04.5 guest, networkd 255.4, boots strictly alternated | 100 boots | 17 persistent hits (95% interval 10.9% to 25.4%) | 0 on all 10 boots whose taint was read (a hit ends the guest before the taint lines print; 3 hits in that sample) | per-boot rows in slot6.tsv (evidence/test-host); first hit 20261127T043602Z-4e208b37f829 |
| v7.3.6 plus the v7.3 fix series plus the same delay | same | 100 boots | 0 (upper 95% bound 3.7%) | 0 on all 10 boots read | same |

No kernel console warning appeared in any boot of either kernel. The
100-boot loop captured only the first ~9 s of each console; the
full-console grep for WARNING, BUG:, Oops, Call Trace and Tainted: was
run on the 10+10 taint sample, and its only match is a userspace line
from the guest's snap service.

Recovery probes on live persistent hits of the first kernel (nested
guest, networkd 262.1): `networkctl up` recovered DHCP in 3.4 s,
`networkctl reconfigure` in 4.0 s, `networkctl down` then `up` in 7.2 s,
a host-side link down for 3 s then up in 8.7 s (runs
20261126T221056Z-2cd91e68fc6d, 20261126T221056Z-55344cdb9f0b, 20261126T221056Z-db9a2fcee0db,
20261126T221056Z-aede3e5264a4). `ip link set down/up` was not tried. A control with no
action had no DHCP after about 330 s of uptime
(20261126T221056Z-9abaa6ca19d8).

## Distribution kernels (supporting)

| Kernel | Host | Test | Result |
| --- | --- | --- | --- |
| Fedora 7.3.4-300.fc45 | nested guests | Go getlink 30,000; no-flood 30,000 | 55; 0 |
| Fedora 7.3.3 | nested guests | Go getlink 5,000 | 19 |
| Fedora 7.2.11 | nested guests | Go getlink 5,000 | 14 |
| Fedora 6.18.60 LTS | nested guests | Go getlink 30,000; netns 5,000 | 0; 0 |
| distribution 7.3.5 | bare-metal host, `unshare -Urn` | Go getlink 11,000; no-flood 11,000; netns 5,000 | 3; 0; 2,413 |
| distribution 7.3.5 | bare-metal host, `unshare -Urn` | nlrace.c old binary, 30 s runs | 9, 6 and 1 violations at about 95k rounds/s |
| distribution 7.3.5 | bare-metal host (i5-13600K), `unshare -Urn` | nlrace.c v2, the reporter's own runs, `-t 60 -f 2` | 4 runs, 1 violation each (about 6.96M to 6.98M rounds: 6,969,308; 6,955,396; 6,983,980; the fourth count was not captured), each exiting 1; example `round 4820920: notification carrier=0, then reply seq=9683268 carrier=1 (stale)` |
| distribution 7.3.5 | bare-metal host, `unshare -Urn` | nlrace.c, two independent reviewers | 0 in 4.68M rounds (`-t 60 -f 2`); 5 in `-t 30 -f 2`; 0 in `-t 20 -f 2`; 1 and 1 in two `-t 60 -f 2` runs. A single clean run proves nothing outside a guest |

## Field observations

- CI rate survey, from the originating issue's records (not reproduced
  in this tree): 4 hits in 12,798 link-ups on Fedora 7.3.4-300.fc45 and
  0 in 12,521 on 6.18.65. Roughly 1,000 boots on a bare-metal host
  showed none.
- Hit 7 (Fedora 7.3.4-300.fc45, systemd 262.1, nested guest, run
  20261126T202437Z-e5ceaa465d36): networkd logged Gained carrier and
  Lost carrier 10.6 ms apart. The frozen guest had NOCARRIER clear,
  operstate UP, carrier_up_count and carrier_down_count 1/1, linkwatch
  idle and an empty networkd socket queue. It recovered only after the
  saved guest was restored.

## Runs that overlapped kernel builds (supporting, not comparable)

These runs shared the host with a kernel build, so their rates are not
comparable across rows or with the serialised runs above.

| Kernel | Test | Result |
| --- | --- | --- |
| kernel.org 7.3.4 base | Go getlink 30,000; no-flood 30,000; netns 5,000; dump 5,000 | 42; 0; 9; 2,751 |
| kernel.org 7.3.4 base | nlrace.c old binary, 60 s runs | 77 to 138 violations per run |
| kernel.org 7.3.4 plus the 50 ms delay | nlrace.c old binary | 116 to 206 per run in about 1,070 rounds |
| kernel.org 7.3.4 plus the fix | netns 5,000; dump 5,000 | 27; 2,949 |
| Fedora 6.18.60 | netns 5,000; dump 5,000 | 0; 1,514 |

## Related reproducer loop (supporting)

A 30-cycle veth and netns loop from an unrelated report, run three
times per mode, with and without a `.network` file marking the link
Unmanaged=yes, on a Fedora 45 GA guest with systemd 262 (262-3.fc45),
20 vCPU host, mitigations off, taint 0 before and after: v7.4-rc4 and
v7.4-rc4 plus the fix both gave 0 for each of the three counted error
lines in every run (runs 20261127T053312Z-1ce31376bfe1,
20261127T053440Z-1ff1e65c4691, 20261127T055326Z-fbe456311937,
20261127T055455Z-99e2b5ded6c2). No change; the symptom was not
reproduced. The console shows no networkd line naming the loop's veth
links, so the zeros do not show that networkd handled those links.
