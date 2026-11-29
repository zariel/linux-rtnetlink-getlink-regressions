#!/bin/sh
# nlrace-c-v3 revalidation: -t 60 -f 2 x5 per kernel, then a static UBSan build
# on one bad and one good kernel. One guest at a time, under the host lock.
cd ~/records || exit 1
SD=serial-20vcpu; HOSTCFG="20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
exec 9>serial.lock
flock -x 9
out=$SD/slot7.tsv
if [ -e $out ]; then echo "refusing: $out exists"; exit 1; fi
printf 'kernel\tflags\trun_id\ttaint(before/after-dummy/end)\tresult\thost\n' > $out

cguest() { # kernel binary tag extra-cmdline label
  k=$1; bin=$2; tag=$3; args=$4; label=$5
  log=$SD/slot7-$k-$tag.log
  if [ -e $log ]; then echo "refusing: $log exists"; exit 1; fi
  echo "$(date -u +%FT%TZ) start $k $tag"
  ./bin/repro28 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage --nlrace-c $PWD/bin/$bin \
    --extra-cmdline "$args" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $log 2>&1
  echo "$(date -u +%FT%TZ) end $k $tag harness-exit=$?"
  r=$(tail -1 $log | cut -d' ' -f1)
  f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
  tb=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}'); te=$(grep -a -h NLC-TAINT-END $f | head -1 | awk '{print $2}')
  sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -E "rounds, [0-9]+ violations|^NLC-RUN " | awk -v k=$k -v r=$r -v t="$tb/$ta/$te" -v h="$HOSTCFG" -v l="$label" '
    /rounds, [0-9]+ violations/ { rounds[$2] = $(NF - 3); viol[$2] = $(NF - 1) }
    /^NLC-RUN / { n = $2; rc = $NF; sub("rc=", "", rc); printf "%s\t%s (run %s)\t%s\t%s\trounds=%s violations=%s exit=%s\t%s\n", k, l, n, r, t, rounds[n], viol[n], rc, h }' >> $out
}

for k in v7.4-rc4 v7.4-rc4-fix mainline-bad mainline-good v7.3.6 v6.18.65; do
  cguest $k nlrace-c-v3 c-f2 "repro.nlc=60 repro.nlcruns=5 repro.nlcflood=2" "nlrace-c-v3 -t 60 -f 2"
done
for k in v7.4-rc4 v7.4-rc4-fix; do
  cguest $k nlrace-c-v3-ubsan ubsan-f2 "repro.nlc=30 repro.nlcruns=1 repro.nlcflood=2" "nlrace-c-v3-ubsan -t 30 -f 2"
done
echo "$(date -u +%FT%TZ) slot7 done"
