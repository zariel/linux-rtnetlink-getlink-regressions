#!/bin/sh
# nlnetns-c-v1: -t 30 -f 4 x5 per kernel, one guest per kernel, under the host lock.
cd ~/records || exit 1
SD=serial-20vcpu; HOSTCFG="20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
exec 9>serial.lock
flock -x 9
out=$SD/slot8.tsv
if [ -e $out ]; then echo "refusing: $out exists"; exit 1; fi
for k in mainline-good mainline-bad v7.3.6 v7.4-rc4; do
  if [ -e $SD/slot8-$k-netns-c.log ]; then echo "refusing: $SD/slot8-$k-netns-c.log exists"; exit 1; fi
done
printf 'kernel\tflags\trun_id\ttaint(before/after-dummy/end)\tmoves\trequests\tenodev\tviolations\texit\tlinux_version\thost\n' > $out

cguest() { # kernel binary tag extra-cmdline label
  k=$1; bin=$2; tag=$3; args=$4; label=$5
  log=$SD/slot8-$k-$tag.log
  echo "$(date -u +%FT%TZ) start $k $tag"
  ./bin/repro28 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage --nlrace-c $PWD/bin/$bin \
    --extra-cmdline "$args" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $log 2>&1
  echo "$(date -u +%FT%TZ) end $k $tag harness-exit=$?"
  r=$(tail -1 $log | cut -d' ' -f1)
  f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
  tb=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}'); te=$(grep -a -h NLC-TAINT-END $f | head -1 | awk '{print $2}')
  lv=$(sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -m1 "Linux version" | tr -d '\r' | tr '\t' ' ')
  sed 's/\x1b\[[0-9;]*m//g' $f | tr -d '\r' | grep -a -E "^NLC-LINE [0-9]+ [0-9.]+ .*: [0-9]+ moves, [0-9]+ requests|^NLC-RUN " | awk -v k=$k -v r=$r -v t="$tb/$ta/$te" -v h="$HOSTCFG" -v l="$label" -v lv="$lv" '
    /^NLC-LINE/ { n = $2; for (i = 1; i <= NF; i++) { if ($i == "moves,") mv[n] = $(i-1); if ($i == "requests") rq[n] = $(i-1); if ($i == "(E") en[n] = $(i-1); if ($i == "violations") vi[n] = $(i-1) } next }
    /^NLC-RUN / { n = $2; rc = $NF; sub("rc=", "", rc); printf "%s\t%s (run %s)\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", k, l, n, r, t, mv[n], rq[n], en[n], vi[n], rc, lv, h }' >> $out
}

for k in mainline-good mainline-bad v7.3.6 v7.4-rc4; do
  cguest $k nlnetns-c-v1 netns-c "repro.nlc=30 repro.nlcruns=5 repro.nlcflood=4" "nlnetns-c-v1 -t 30 -f 4"
done
echo "$(date -u +%FT%TZ) slot8 done"
