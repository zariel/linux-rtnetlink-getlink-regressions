#!/bin/sh
# Slot 4: the deterministic rtnl_getlink selftest, 20 runs in one guest per kernel, on -uffd variants (small config + USERFAULTFD).
cd ~/records
SD=serial-20vcpu; HOSTCFG="small config + USERFAULTFD (-uffd variants), 20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial && ! systemctl --user is-active -q getlink-slot2 && ! systemctl --user is-active -q getlink-slot3; do sleep 30; done
exec 9>serial.lock
flock -x 9
out=$SD/slot4b.tsv
printf 'kernel\tbuild_seconds\tuserfaultfd\trun_id\ttaint(before/end)\tpass\tfail\tskip\thost\n' > $out
[ "$(sha256sum bin/rtnl_getlink-selftest | cut -d' ' -f1)" = 7459d6822f09a2cb897c8dbb94426228c3dab51ab6338fceae6a21d5cffd7367 ] || { echo "selftest checksum mismatch" > $SD/slot4b.error; exit 1; }

for k in mainline-good-uffd mainline-bad-uffd v7.4-rc4-uffd v7.4-rc4-fix-uffd; do
  t0=$(date +%s)
  echo "$(date -u +%T) $k: build"
  ./kbuild/build-one.sh $k > $SD/slot4b-$k-build.log 2>&1
  bs=$(( $(date +%s) - t0 ))
  echo "$(date -u +%T) $k: build wall-clock ${bs}s"
  [ -s kbuild/out/$k/bzImage ] || { echo "$k: no bzImage"; printf '%s\t%s\tno-bzImage\n' $k $bs >> $out; continue; }
  uf=$(grep -E "^(# )?CONFIG_USERFAULTFD[= ]" kbuild/out/$k/.config | head -1)
  ./bin/repro25 run --state $PWD/state --profile mini --kernel-image $PWD/kbuild/out/$k/bzImage --nlrace $PWD/bin/rtnl_getlink-selftest \
    --extra-cmdline "repro.selftest=20" --lease-timeout 3000s --timeout 3000s --count 1 --concurrency 1 > $SD/slot4b-$k.log 2>&1
  r=$(tail -1 $SD/slot4b-$k.log | cut -d' ' -f1)
  f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
  tb=$(grep -a -h ST-TAINT-BEFORE $f | head -1 | awk '{print $2}'); te=$(grep -a -h ST-TAINT-END $f | head -1 | awk '{print $2}')
  runs=$(sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -h "^ST-RUN ")
  pass=$(echo "$runs" | grep -c "ok 1 .*reply_from_target_netns" ); fail=$(echo "$runs" | grep -c "not ok 1"); skip=$(echo "$runs" | grep -c -i skip)
  # A "not ok" line also contains "ok 1", so passes are the ST-RUN lines without "not ok" and without SKIP.
  pass=$(echo "$runs" | grep -v "not ok" | grep -v -i skip | grep -c "ok 1")
  printf '%s\t%s\t%s\t%s\t%s/%s\t%s\t%s\t%s\t%s\n' "$k" "$bs" "$uf" "$r" "$tb" "$te" "$pass" "$fail" "$skip" "$HOSTCFG" >> $out
  echo "$runs" > $SD/slot4b-$k.runs
done
echo "$(date -u +%T) slot4b done"
