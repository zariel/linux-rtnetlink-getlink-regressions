#!/bin/sh
# After pass 2 and slot2: v7.4-rc4 control netns 20k; build and test v7.4-rc4-fix and v7.4-rc4-fix-debug.
cd ~/records
SD=serial-20vcpu; HOSTCFG="20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial && ! systemctl --user is-active -q getlink-slot2; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot3.tsv
printf 'kernel\ttest\trun_id\ttaint(before/after-dummy/end)\tresult\thost\n' > $out

guest() { # kernel tag extra-cmdline flag bin
  k=$1; tag=$2; args=$3; flag=$4; bin=$5
  ./bin/repro22 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage $flag $bin \
    --extra-cmdline "$args" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $SD/slot3-$k-$tag.log 2>&1
  r=$(tail -1 $SD/slot3-$k-$tag.log | cut -d' ' -f1)
  echo "$r $(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)"
}

dbggrep() { # serial.log -> counts of the debug patterns
  sed 's/\x1b\[[0-9;]*m//g' $1 | grep -a -c -E "WARNING|possible circular locking|BUG:|KASAN|suspicious RCU|sleeping function" 
}

xguest() { # kernel tag bin args
  k=$1; tag=$2; bin=$3; a=$4
  set -- $(guest $k $tag "repro.nlxargs=$a" --nlrace $PWD/bin/$bin)
  r=$1; f=$2
  tb=$(grep -a -h NLX-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLX-TAINT " $f | head -1 | awk '{print $2}'); te=$(grep -a -h NLX-TAINT-END $f | head -1 | awk '{print $2}')
  printf '%s\t%s %s\t%s\t%s/%s/%s\t%s\tdebug-pattern-lines=%s\t%s\n' "$k" "$bin" "$a" "$r" "$tb" "$ta" "$te" "$(grep -a -h NLX-RESULT $f | head -1 | cut -c1-240)" "$(dbggrep $f)" "$HOSTCFG" >> $out
}

cguest() { # kernel
  k=$1
  set -- $(guest $k c-f2 "repro.nlc=60 repro.nlcruns=5 repro.nlcflood=2" --nlrace-c $PWD/bin/nlrace-c-v2)
  r=$1; f=$2
  tb=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}'); te=$(grep -a -h NLC-TAINT-END $f | head -1 | awk '{print $2}')
  dp=$(dbggrep $f)
  sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -E "rounds, [0-9]+ violations|^NLC-RUN " | awk -v k=$k -v r=$r -v t="$tb/$ta/$te" -v h="$HOSTCFG" -v dp=$dp '
    /rounds, [0-9]+ violations/ { rounds[$2] = $(NF - 3); viol[$2] = $(NF - 1) }
    /^NLC-RUN / { n = $2; rc = $NF; sub("rc=", "", rc); printf "%s\tnlrace-c-v2 -t 60 -f 2 (run %s)\t%s\t%s\trounds=%s violations=%s exit=%s debug-pattern-lines=%s\t%s\n", k, n, r, t, rounds[n], viol[n], rc, dp, h }' >> $out
}

bundle() { # kernel
  k=$1
  cguest $k
  xguest $k getlink30k nlrace-go-v2 "-create,-flooders,4,-n,30000,-json"
  xguest $k flood0-10k nlrace-go-v2 "-create,-flooders,0,-n,10000,-json"
  xguest $k netns20k nlrace-ext-v2 "-create,-mode,netns,-n,20000,-json"
}

echo "$(date -u +%T) control v7.4-rc4 netns 20k"
xguest v7.4-rc4 netns20k nlrace-ext-v2 "-create,-mode,netns,-n,20000,-json"

for k in v7.4-rc4-fix v7.4-rc4-fix-debug; do
  t0=$(date +%s)
  echo "$(date -u +%T) $k: build"
  ./kbuild/build-one.sh $k > $SD/slot3-$k-build.log 2>&1
  bs=$(( $(date +%s) - t0 ))
  echo "$(date -u +%T) $k: build wall-clock ${bs}s"
  printf '%s\tbuild-seconds\t-\t-\t%s\t%s\n' "$k" "$bs" "$HOSTCFG" >> $out
  if [ ! -s kbuild/out/$k/bzImage ]; then echo "$k: no bzImage"; continue; fi
  case $k in *-debug)
    for o in DEBUG_KERNEL PROVE_LOCKING DEBUG_LOCKDEP LOCKDEP DEBUG_ATOMIC_SLEEP KASAN KASAN_GENERIC KASAN_INLINE DEBUG_NET PROVE_RCU; do
      printf '%s\tconfig CONFIG_%s\t-\t-\t%s\t%s\n' "$k" $o "$(grep -E "^(# )?CONFIG_$o[= ]" kbuild/out/$k/.config | head -1)" "$HOSTCFG" >> $out
    done ;;
  esac
  echo "$(date -u +%T) $k: bundle"
  bundle $k
done
echo "$(date -u +%T) slot3 done"
