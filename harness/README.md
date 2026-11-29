# Virtio carrier reproduction harness

Measures virtio-net carrier flaps across fresh local KVM boots. The module is
self-contained (standard library only, no imports from the product repository) and builds with plain `go build`.
It drives system libvirt and needs a host with KVM. Tools it calls (qemu-img, rpm2cpio, cpio,
depmod, a static busybox, sfdisk and so on) are run through `nix shell nixpkgs#...` when absent.

## Inputs by profile

| Profile | Needs |
| --- | --- |
| `mini` | Fedora kernel RPM sets (`kernel-core`, `kernel-modules-core`, `kernel-modules` for the chosen `--kernel`), one directory per set, passed as `--kernel-rpms DIR`. The harness builds a busybox initrd from `mini-init`. This is the profile used for the evidence in this bundle. |
| `fedora` | A Fedora cloud qcow2 (`--image`); `fedora-user-data` is the NoCloud seed. |
| `ubuntu` | A cloud-image disk (`--image`) and a kernel (`--kernel-image`) booted directly; `--user-data FILE` supplies the NoCloud seed (built as a FAT image with mtools) and `--guest-cmdline` replaces the whole kernel command line. |
| `osimage`, `sysd` | Build artifacts of an OS image checkout (`OS_ROOT`, `_build/mkosi/<image-prefix>.{vmlinuz,initrd,squashfs}` with `--image-prefix`, default `runtime-root`, and `installer.{vmlinuz,initrd}`). Build them with that project's mkosi workflow; they are not part of this bundle. Not needed to reproduce the bug. |

## Use

```sh
export STATE="$(mktemp -d)"
go build -o "$STATE/repro" .
"$STATE/repro" prepare --state "$STATE" --profile mini --kernel 7.3.4 --kernel-rpms "$RPMS"
"$STATE/repro" run --state "$STATE" --profile mini --kernel 7.3.4 --kernel-rpms "$RPMS" --count 12 --concurrency 6
"$STATE/repro" report --state "$STATE" --run RUN_ID
"$STATE/repro" bounce --hit "$STATE/runs/RUN_ID/hits/DOMAIN" --action link-bounce
"$STATE/repro" clean --state "$STATE" --run RUN_ID --include-frozen
```

`--kernel 7.3.4|7.3.3|lts|7.2.11` selects the RPM set. A custom kernel from `../kernels` can be
booted with `--profile sysd --kernel-image` (needs OS_ROOT) or by adapting `artifacts.go`.
Each worker reuses its DHCP identity across boots and retained hits keep their MAC. Use
`--stop-on-hit` to stop after a hit or `--max-frozen 0` to retain no guests. `--nlrace BIN`
with `--extra-cmdline repro.nlrace=N` runs the static `../nlrace/c` reproducer inside the mini
guest. Reports and captures stay under `--state`. Cleanup retains frozen guests unless
`--include-frozen` is given.
Evidence under `../evidence/` keeps the harness's original domain names, which the publish build renders as `{domain}`.

More run options: `--nlrace-c BIN` includes the static `nlrace.c` reproducer in the mini initrd (`repro.nlc=SECONDS` on the command line), `--observe MARKER` ignores carrier classification and waits for that console marker (or the timeout), and `--taint-probe` keeps an ok `ubuntu` guest alive up to 30 s until the console shows `R-TAINT-END`, so a user-data command can print the kernel taint.

## Vanilla-kernel runs

The vanilla results (v7.3.6, v7.4-rc4, v6.18.65) booted a kernel built by `../kernels/build.sh` straight
into the mini initrd, with the Go `nlrace` built static and passed as `--nlrace`:

```sh
"$STATE/repro" run --state "$STATE" --profile mini --kernel-image "$KERNELS/v7.4-rc4/bzImage" \
  --nlrace "$NLRACE" --extra-cmdline "repro.nlrace=30000 repro.nldummy=1 repro.nlflood=4" \
  --count 1 --concurrency 1
```

With `repro.nldummy=1` the guest loads the dummy device module (supplied with `--initrd-overlay`
when the kernel builds it as a module) and `mini-init` runs the Go reproducer on a dummy device it creates:

```sh
/bin/nlrace -create -dev nlrace0 -toggle carrier -flooders 4 -n 30000 -json
```

`repro.nlflood=0` runs the no-flood control (`-flooders 0`, 10000 iterations in the recorded runs).
The console records one `NLRACE-RESULT` line with the JSON result and the kernel taint before and after.
