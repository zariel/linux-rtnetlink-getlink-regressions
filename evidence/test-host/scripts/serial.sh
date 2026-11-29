#!/bin/sh
# Serialised kernel matrix: for each kernel, take the host lock, build (no-op when built), run the
# identical bundle of five mini guests in parallel, write ~/records/serial/<name>.json, release the lock.
# Everything that boots a VM or builds a kernel on this host takes ~/records/serial.lock.
cd ~/records
SD=${SERIALDIR:-serial}; HOSTCFG=${HOSTCFG:-unspecified}
mkdir -p $SD
KERNELS=${KERNELS:-"series-base series-merge mainline-good mainline-bad v7.3.6 v7.4-rc4 v6.18.65"}
# build-one.sh is delivered by the kernel-build worker; the series needs it.
until [ -x kbuild/build-one.sh ]; do sleep 30; done
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24

run_guest() { # kernel test extra-cmdline
  k=$1; t=$2; args=$3
  sel="--kernel-image $PWD/kbuild/out/$k/bzImage"
  [ -f kbuild/out/$k/modules-overlay.cpio ] && sel="$sel --initrd-overlay $PWD/kbuild/out/$k/modules-overlay.cpio"
  ./bin/repro20 run --state $PWD/state --profile mini $sel --nlrace $PWD/bin/nlrace-ext --nlrace-c $PWD/bin/nlrace-c-static \
    --extra-cmdline "$args" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $SD/$k-$t.log 2>&1
}

serlog() { # kernel test -> path of the guest's serial log
  r=$(tail -1 $SD/$1-$2.log | cut -d' ' -f1)
  ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1
}

write_json() { # kernel
  k=$1
  {
    printf '{"kernel":"%s","host":"%s","build_seconds":%s,"tests":{' "$k" "$HOSTCFG" "$(cat $SD/$k.build-seconds 2>/dev/null || echo null)"
    sep=
    for t in getlink flood0 netns dump; do
      f=$(serlog $k $t); [ -n "$f" ] || continue
      line=$(grep -a -h NLRACE-RESULT $f | head -1)
      before=$(grep -a -h NLRACE-TAINT-BEFORE $f | head -1 | awk '{print $2}')
      after=$(grep -a -h "NLRACE-TAINT " $f | head -1 | awk '{print $2}')
      it=$(echo "$line" | sed 's/.*"iterations":\([0-9]*\).*/\1/')
      vi=$(echo "$line" | sed 's/.*"violations":\([0-9]*\).*/\1/')
      printf '%s"%s":{"iterations":%s,"violations":%s,"tainted_before":%s,"tainted_after":%s}' "$sep" $t "${it:-null}" "${vi:-null}" "${before:-null}" "${after:-null}"
      sep=,
    done
    f=$(serlog $k c)
    if [ -n "$f" ]; then
      before=$(grep -a -h NLC-TAINT-BEFORE $f | head -1 | awk '{print $2}')
      after=$(grep -a -h "NLC-TAINT " $f | head -1 | awk '{print $2}')
      runs=$(grep -a -h "NLC-LINE .* rounds, " $f | sed 's/.*: \([0-9]*\) rounds, \([0-9]*\) violations.*/{"rounds":\1,"violations":\2}/' | paste -sd, -)
      printf '%s"c":{"tainted_before":%s,"tainted_after":%s,"runs":[%s]}' "$sep" "${before:-null}" "${after:-null}" "$runs"
    fi
    printf '}}\n'
  } > $SD/$k.json
}

speed() { # kernel: 10 runs each of nlrace.c and Go nlrace, 60 s, 4 flooders, one guest
  k=$1
  run_guest $k speed "repro.nlc=60 repro.nlcruns=10 repro.nlcflood=4 repro.nlgod=60 repro.nlgoruns=10 repro.nldummy=1"
  f=$(serlog $k speed)
  [ -n "$f" ] || return
  sed 's/\x1b\[[0-9;]*m//g' $f | awk -v k=$k -v host="$HOSTCFG" -f speed.awk > $SD/speed.json
}

for k in $KERNELS; do
  (
    flock -x 9
    echo "$(date -u +%T) $k: build"
    t0=$(date +%s)
    [ -x kbuild/build-one.sh ] && ./kbuild/build-one.sh $k
    build_s=$(( $(date +%s) - t0 ))
    echo "$(date -u +%T) $k: build wall-clock ${build_s}s"
    echo $build_s > $SD/$k.build-seconds
    if [ ! -f kbuild/out/$k/bzImage ]; then echo "$(date -u +%T) $k: no bzImage, skipped"; exit 0; fi
    echo "$(date -u +%T) $k: bundle"
    run_guest $k getlink "repro.nlrace=30000 repro.nldummy=1 repro.nlflood=4" &
    run_guest $k flood0  "repro.nlrace=10000 repro.nldummy=1 repro.nlflood=0" &
    run_guest $k netns   "repro.nlrace=5000 repro.nldummy=1 repro.nlmode=netns" &
    run_guest $k dump    "repro.nlrace=5000 repro.nldummy=1 repro.nlmode=dump" &
    run_guest $k c       "repro.nlc=60" &
    wait
    write_json $k
    echo "$(date -u +%T) $k: wrote $SD/$k.json"
    [ "$k" = series-merge ] && { echo "$(date -u +%T) $k: speed"; speed $k; echo "$(date -u +%T) $k: wrote $SD/speed.json"; }
  ) 9>serial.lock
done
echo "$(date -u +%T) done"
