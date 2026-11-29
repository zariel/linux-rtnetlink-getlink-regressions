#!/bin/sh
# Same-binary control: nlrace-c-v2 -t 60 -f 2 x5 on the pass 2 v7.4-rc4 build, one guest alone.
cd ~/records
SD=serial-20vcpu; HOSTCFG="20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial && ! systemctl --user is-active -q getlink-slot2 && ! systemctl --user is-active -q getlink-slot3; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot3c.tsv
printf 'kernel\tflags\trun_id\ttaint(before/after-dummy/end)\tresult\thost\n' > $out
k=v7.4-rc4
./bin/repro25 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage --nlrace-c $PWD/bin/nlrace-c-v2 \
  --extra-cmdline "repro.nlc=60 repro.nlcruns=5 repro.nlcflood=2" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $SD/slot3c-$k.log 2>&1
r=$(tail -1 $SD/slot3c-$k.log | cut -d' ' -f1)
f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
tb=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}'); te=$(grep -a -h NLC-TAINT-END $f | head -1 | awk '{print $2}')
sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -E "rounds, [0-9]+ violations|^NLC-RUN " | awk -v k=$k -v r=$r -v t="$tb/$ta/$te" -v h="$HOSTCFG" '
  /rounds, [0-9]+ violations/ { rounds[$2] = $(NF - 3); viol[$2] = $(NF - 1) }
  /^NLC-RUN / { n = $2; rc = $NF; sub("rc=", "", rc); printf "%s\tnlrace-c-v2 -t 60 -f 2 (run %s)\t%s\t%s\trounds=%s violations=%s exit=%s\t%s\n", k, n, r, t, rounds[n], viol[n], rc, h }' >> $out
echo "$(date -u +%T) slot3c done"
