#!/bin/sh
# Slot 6c: more 736amp boots (same harness, image and logging as slot 6b) until 736amp has 10 boots with both taint reads.
cd ~/records
SD=serial-20vcpu
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-slot5 && ! systemctl --user is-active -q getlink-slot6b; do sleep 30; done
exec 9>serial.lock
flock -x 9
running=$(virsh -c qemu:///system list --state-running --name | grep '^domain-' || true)
if [ -n "$running" ]; then echo "guard: running guests: $running" >&2; exit 125; fi
out=$SD/slot6c.tsv
printf 'seq\tkernel\trun_id\tclass\tsince_boot_ms\ttaint_early\ttaint_end\tfault_lines\tsnapd_lines\n' > $out
IMG=$PWD/images/noble-server-cloudimg-amd64.img
have=$(awk -F'\t' 'NR>1 && $2=="736amp" && $6!="missing" && $7!="missing" {n++} END {print n+0}' $SD/slot6b.tsv)
i=1
while [ "$have" -lt 10 ] && [ $i -le 60 ]; do
  k=736amp
  ./bin/repro28 run --state $PWD/state --profile ubuntu --image $IMG --kernel-image $PWD/kbuild/out/$k/bzImage --taint-probe \
    --user-data $PWD/$SD/slot6b-user-data.yaml --count 1 --concurrency 1 --max-frozen 0 --timeout 180s > $SD/slot6c-$i-$k.log 2>&1
  r=$(tail -1 $SD/slot6c-$i-$k.log | cut -d' ' -f1)
  b=$(ls -d state/runs/$r/boots/* 2>/dev/null | head -1)
  cls=$(grep -h '"class"' $b/iteration.json 2>/dev/null | head -1 | sed 's/.*: "\(.*\)".*/\1/')
  sb=$(grep -h '"since_boot_ms"' $b/iteration.json 2>/dev/null | head -1 | sed 's/[^0-9]//g')
  te=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -o 'R-TAINT-EARLY [0-9]*' | head -1 | awk '{print $2}')
  tn=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -o 'R-TAINT-END [0-9]*' | head -1 | awk '{print $2}')
  wl=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -E 'WARNING|BUG:|Oops|Call Trace|Tainted:' | grep -a -v 'snapd\[' | wc -l)
  sn=$(sed 's/\x1b\[[0-9;]*m//g' $b/serial.log 2>/dev/null | grep -a -E 'WARNING|BUG:|Oops|Call Trace|Tainted:' | grep -a -c 'snapd\[')
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' $i $k $r "$cls" "$sb" "${te:-missing}" "${tn:-missing}" "$wl" "$sn" >> $out
  [ -n "$te" ] && [ -n "$tn" ] && have=$((have + 1))
  i=$((i + 1))
done
echo "$(date -u +%T) slot6c done: 736amp boots with both taint reads: $have"
