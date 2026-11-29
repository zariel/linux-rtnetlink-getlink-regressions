#!/bin/sh
# Slot 6: 736 A/B. 736amp against 736sfixamp (v7.3.6 + series + 50 ms sleep), 100 boots each, alternating, stock Ubuntu noble cloud image.
cd ~/records
SD=serial-20vcpu
HOSTCFG="Fedora-config recipe + BTF kernels, Ubuntu 24.04.5 noble image serial 20261017 (networkd 255.4), 20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial && ! systemctl --user is-active -q getlink-slot2 && ! systemctl --user is-active -q getlink-slot3 \
   && ! systemctl --user is-active -q getlink-slot3c && ! systemctl --user is-active -q getlink-slot4b && ! systemctl --user is-active -q getlink-slot5; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot6.tsv
printf 'seq\tkernel\trun_id\tclass\tsince_boot_ms\ttaint\tguest_kernel\tfault_lines\n' > $out
IMG=$PWD/images/noble-server-cloudimg-amd64.img

for p in 0001 0002; do :; done
{
  echo "patch sha256 (as applied, in order):"
  sha256sum kbuild/patches/736/amp.patch kbuild/patches/736/0001-*.patch kbuild/patches/736/0002-*.patch kbuild/patches/736/fixamp-series-v7.3.patch
} > $SD/slot6-patches.txt

# Taint is read at the cloud-init local stage (before networkd starts) so the line exists even when the harness ends the guest early.
cat > $SD/slot6-user-data.yaml <<'EOT'
#cloud-config
bootcmd:
  - [ sh, -c, "echo R-TAINT $(cat /proc/sys/kernel/tainted) > /dev/ttyS0" ]
EOT

for k in 736amp 736sfixamp; do
  t0=$(date +%s)
  echo "$(date -u +%T) $k: build"
  ./kbuild/build-one.sh $k > $SD/slot6-$k-build.log 2>&1
  bs=$(( $(date +%s) - t0 ))
  echo "$(date -u +%T) $k: build wall-clock ${bs}s"
  printf '# %s build_seconds=%s btf=%s\n' $k $bs "$(grep -E '^(# )?CONFIG_DEBUG_INFO_BTF[= ]' kbuild/out/$k/.config | head -1) / $(grep -E '^(# )?CONFIG_BPF_SYSCALL[= ]' kbuild/out/$k/.config | head -1)" >> $out
  [ -s kbuild/out/$k/bzImage ] || { echo "$k: no bzImage"; exit 1; }
done

frozen=0
i=1
while [ $i -le 100 ]; do
  for k in 736amp 736sfixamp; do
    mf=$(( 1 - frozen )); [ $mf -lt 0 ] && mf=0
    ./bin/repro26 run --state $PWD/state --profile ubuntu --image $IMG --kernel-image $PWD/kbuild/out/$k/bzImage \
      --user-data $PWD/$SD/slot6-user-data.yaml --count 1 --concurrency 1 --max-frozen $mf --timeout 180s > $SD/slot6-$i-$k.log 2>&1
    r=$(tail -1 $SD/slot6-$i-$k.log | cut -d' ' -f1)
    b=$(ls -d state/runs/$r/boots/* 2>/dev/null | head -1)
    cls=$(grep -h '"class"' $b/iteration.json 2>/dev/null | head -1 | sed 's/.*: "\(.*\)".*/\1/')
    sb=$(grep -h '"since_boot_ms"' $b/iteration.json 2>/dev/null | head -1 | sed 's/[^0-9]//g')
    tn=$(grep -a -h "R-TAINT" $b/serial.log 2>/dev/null | head -1 | awk '{print $2}')
    wl=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -c -E 'WARNING|BUG:|Oops|Call Trace|Tainted:')
    gk=$(grep -a -h -o "Linux version [^ ]*" $b/serial.log 2>/dev/null | head -1 | awk '{print $3}')
    case $cls in hit|hit-nolink) [ -d state/runs/$r/hits ] && ls state/runs/$r/hits/* >/dev/null 2>&1 && frozen=1 ;; esac
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' $i $k $r "$cls" "$sb" "${tn:-}" "$gk" "$wl" >> $out
  done
  i=$((i + 1))
done
echo "$(date -u +%T) slot6 done"
