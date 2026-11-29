#!/bin/sh
# Slot 6b: 10 + 10 alternating boots of 736amp and 736sfixamp with taint read early and at the end.
cd ~/records
SD=serial-20vcpu
HOSTCFG="Fedora-config recipe + BTF kernels, Ubuntu 24.04.5 noble image serial 20261017 (networkd 255.4), 20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-slot5 && ! systemctl --user is-active -q getlink-slot6; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot6b.tsv
printf 'seq\tkernel\trun_id\tclass\tsince_boot_ms\ttaint_early\ttaint_end\tfault_lines\n' > $out
IMG=$PWD/images/noble-server-cloudimg-amd64.img

cat > $SD/slot6b-user-data.yaml <<EOT
#cloud-config
bootcmd:
  - [ sh, -c, "echo R-TAINT-EARLY \$(cat /proc/sys/kernel/tainted) > /dev/console" ]
runcmd:
  - [ sh, -c, "echo R-TAINT-END \$(cat /proc/sys/kernel/tainted) > /dev/console" ]
EOT
i=1
while [ $i -le 10 ]; do
  for k in 736amp 736sfixamp; do
    ./bin/repro28 run --state $PWD/state --profile ubuntu --image $IMG --kernel-image $PWD/kbuild/out/$k/bzImage --taint-probe \
      --user-data $PWD/$SD/slot6b-user-data.yaml --count 1 --concurrency 1 --max-frozen 0 --timeout 180s > $SD/slot6b-$i-$k.log 2>&1
    r=$(tail -1 $SD/slot6b-$i-$k.log | cut -d' ' -f1)
    b=$(ls -d state/runs/$r/boots/* 2>/dev/null | head -1)
    cls=$(grep -h '"class"' $b/iteration.json 2>/dev/null | head -1 | sed 's/.*: "\(.*\)".*/\1/')
    sb=$(grep -h '"since_boot_ms"' $b/iteration.json 2>/dev/null | head -1 | sed 's/[^0-9]//g')
    te=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -o 'R-TAINT-EARLY [0-9]*' | head -1 | awk '{print $2}')
    tn=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -o 'R-TAINT-END [0-9]*' | head -1 | awk '{print $2}')
    wl=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -c -E 'WARNING|BUG:|Oops|Call Trace|Tainted:')
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' $i $k $r "$cls" "$sb" "${te:-missing}" "${tn:-missing}" "$wl" >> $out
  done
  i=$((i + 1))
done
echo "$(date -u +%T) slot6b done"
