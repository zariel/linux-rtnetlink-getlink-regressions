#!/bin/sh
# Slot (a) and (b): single guests, one at a time, under the host lock, after pass 2 ends.
cd ~/records
SD=serial-20vcpu; HOSTCFG="20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot2.tsv
printf 'kernel\tflags\trun_id\tcheck\tdetail\thost\n' > $out

guest() { # kernel tag extra-cmdline binary-flag binary-path
  k=$1; tag=$2; args=$3; flag=$4; bin=$5
  ./bin/repro21 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage $flag $bin \
    --extra-cmdline "$args" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $SD/slot2-$k-$tag.log 2>&1
  r=$(tail -1 $SD/slot2-$k-$tag.log | cut -d' ' -f1)
  f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
  echo "$r $f"
}

cguest() { # kernel flooders
  k=$1; fl=$2
  set -- $(guest $k c-f$fl "repro.nlc=60 repro.nlcruns=5 repro.nlcflood=$fl" --nlrace-c $PWD/bin/nlrace-c-v2)
  r=$1; f=$2
  tb=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}')
  sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -E "^NLC-LINE [0-9]+ [0-9.]+ .*rounds, [0-9]+ violations|^NLC-RUN " | awk -v k=$k -v fl=$fl -v r=$r -v tb=$tb -v ta=$ta -v h="$HOSTCFG" '
    /rounds, [0-9]+ violations/ { rounds[$2] = $(NF - 3); viol[$2] = $(NF - 1) }
    /^NLC-RUN / { n = $2; rc = $NF; sub("rc=", "", rc); printf "%s\t-t 60 -f %s (run %s)\t%s\ttaint %s/%s\trounds=%s violations=%s exit=%s\t%s\n", k, fl, n, r, tb, ta, rounds[n], viol[n], rc, h }' >> $out
}

xguest() { # kernel tag bin args
  k=$1; tag=$2; bin=$3; a=$4
  set -- $(guest $k $tag "repro.nlxargs=$a" --nlrace $PWD/bin/$bin)
  r=$1; f=$2
  tb=$(grep -a -h NLX-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLX-TAINT " $f | head -1 | awk '{print $2}')
  printf '%s\t%s %s\t%s\ttaint %s/%s\t%s\t%s\n' "$k" "$bin" "$a" "$r" "$tb" "$ta" "$(grep -a -h NLX-RESULT $f | head -1 | cut -c1-260)" "$HOSTCFG" >> $out
}

echo "$(date -u +%T) slot a"
cguest mainline-good 2
cguest mainline-bad 2
cguest mainline-bad 4
echo "$(date -u +%T) slot b"
xguest mainline-bad go-flooders4 nlrace-go-v2 "-create,-flooders,4,-duration,60s,-json"
xguest mainline-bad go-flooders0 nlrace-go-v2 "-create,-flooders,0,-duration,60s,-json"
xguest mainline-bad ext-netns nlrace-ext-v2 "-create,-mode,netns,-duration,60s,-json"
echo "$(date -u +%T) slot2 done"
