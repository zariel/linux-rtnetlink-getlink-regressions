#!/bin/sh
# systemd/systemd#43928 check: Fedora cloud guest (systemd 262.1) on v7.4-rc4 and v7.4-rc4+series patches, one shared Fedora-config guest config.
cd ~/records
SD=serial-20vcpu
HOSTCFG="guestcfg (Fedora recipe + VETH, CGROUP_BPF, BPF_SYSCALL), Fedora cloud guest, 20 vCPU, L1 6.18.64 mitigations=off"
export OS_ROOT=$PWD/os-checkout GETLINK_SLOTS=24
until ! systemctl --user is-active -q getlink-serial && ! systemctl --user is-active -q getlink-slot2 && ! systemctl --user is-active -q getlink-slot3; do sleep 30; done
exec 9>serial.lock
flock -x 9
# Refuse to boot while any domain guest is running (a stopped unit leaves its guests behind in libvirt).
running=$(virsh -c qemu:///system list --state-running --name | grep '^domain-' || true)
if [ -n "$running" ]; then echo "guard: running guests: $running" >&2; exit 125; fi
out=$SD/slot5.tsv
printf 'kernel\tmode\trun_id\tcheck\tresult\thost\n' > $out
IMG=$PWD/images/Fedora-Cloud-Base-Generic-45-1.4.x86_64.qcow2

userdata() { # mode file -> writes user-data to $2
  {
    printf '#cloud-config\nwrite_files:\n  - path: /root/repro-loop.sh\n    permissions: "0755"\n    content: |\n'
    sed 's/^/      /' repro-loop.sh
    printf '  - path: /root/00-veth-repro.network\n    content: |\n'
    sed 's/^/      /' 00-veth-repro.network
    cat <<EOT
  - path: /root/run43928.sh
    permissions: "0755"
    content: |
      #!/bin/sh
      MODE=$1
      echo "R43928-TAINT-BEFORE \$(cat /proc/sys/kernel/tainted)"
      set -x
      command -v networkctl >/dev/null || timeout 180 dnf -y install systemd-networkd
      mkdir -p /etc/systemd/network
      printf '[Match]\\nName=en*\\n[Network]\\nDHCP=yes\\n' > /etc/systemd/network/10-repro.network
      timeout 30 systemctl stop NetworkManager
      timeout 30 systemctl mask NetworkManager
      timeout 30 systemctl unmask systemd-networkd
      timeout 30 systemctl start systemd-networkd
      set +x
      sleep 8
      echo "R43928-VERSIONS \$(uname -r) \$(systemctl --version | head -1) networkd=\$(systemctl is-active systemd-networkd)"
      networkctl list --no-pager
      sleep 5
      if [ \$MODE = file ]; then
        cp /root/00-veth-repro.network /run/systemd/network/
        networkctl reload
        sleep 2
      fi
      if [ \$MODE != check ]; then
        for r in 1 2 3; do
          t0=\$(date +%s)
          sh /root/repro-loop.sh
          sleep 5
          j=\$(journalctl -u systemd-networkd --since "@\$t0" --no-pager)
          echo "R43928-RUN \$r mode=\$MODE update_link_state=\$(echo "\$j" | grep -c 'Failed to update link state: No such device') failed_frequently=\$(echo "\$j" | grep -c 'entered the failed state frequently') wait_init=\$(echo "\$j" | grep -c 'Failed to wait for the interface to be initialized: No such device')"
        done
      fi
      echo "R43928-TAINT-AFTER \$(cat /proc/sys/kernel/tainted)"
      echo R43928-DONE
runcmd:
  - [ systemd-run, --no-block, --unit=repro43928, -p, StandardOutput=journal+console, -p, StandardError=journal+console, /bin/sh, /root/run43928.sh ]
EOT
  } > $2
}

guest() { # kernel mode
  k=$1; m=$2
  userdata $m $SD/slot5-user-data-$m.yaml
  ./bin/repro26 run --state $PWD/state --profile ubuntu --image $IMG --kernel-image $PWD/kbuild/out/$k/bzImage \
    --user-data $PWD/$SD/slot5-user-data-$m.yaml --guest-cmdline "console=ttyS0,115200n8 root=/dev/vda3 rootfstype=btrfs rootflags=subvol=root rw loglevel=6 systemd.journald.forward_to_console=1 systemd.journald.max_level_console=info" --observe R43928-DONE --timeout 900s --count 1 --concurrency 1 > $SD/slot5-$k-$m.log 2>&1
  r=$(tail -1 $SD/slot5-$k-$m.log | cut -d' ' -f1)
  f=$(ls state/runs/$r/boots/*/serial.log 2>/dev/null | head -1)
  tb=$(grep -a -h R43928-TAINT-BEFORE $f | head -1 | awk '{print $2}'); ta=$(grep -a -h R43928-TAINT-AFTER $f | head -1 | awk '{print $2}')
  ver=$(grep -a -h R43928-VERSIONS $f | head -1 | cut -c1-120)
  printf '%s\t%s\t%s\ttaint %s/%s %s\t' "$k" "$m" "$r" "$tb" "$ta" "$ver" >> $out
  sed 's/\x1b\[[0-9;]*m//g' $f | grep -a -h -E "^R43928-RUN|R43928-DONE" | sed 's/\r//' | paste -sd'|' - | cut -c1-600 >> $out
  printf '\t%s\n' "$HOSTCFG" >> $out
}

for k in v7.4-rc4-guestcfg v7.4-rc4-fix-guestcfg; do
  t0=$(date +%s)
  echo "$(date -u +%T) $k: build"
  ./kbuild/build-one.sh $k > $SD/slot5-$k-build.log 2>&1
  bs=$(( $(date +%s) - t0 ))
  echo "$(date -u +%T) $k: build wall-clock ${bs}s"
  printf '%s\tbuild-seconds\t-\t-\t%s\t%s\n' "$k" "$bs" "$HOSTCFG" >> $out
  [ -s kbuild/out/$k/bzImage ] || { echo "$k: no bzImage"; continue; }
  for o in VETH CGROUP_BPF BPF_SYSCALL BTRFS_FS VIRTIO_BLK; do
    printf '%s\tconfig CONFIG_%s\t-\t-\t%s\t%s\n' "$k" $o "$(grep -E "^(# )?CONFIG_$o[= ]" kbuild/out/$k/.config | head -1)" "$HOSTCFG" >> $out
  done
  echo "$(date -u +%T) $k: boot check"
  guest $k check
  # Stop here if the stock guest does not boot cleanly with networkd active.
  if ! grep -a -q "networkd=active" $(ls state/runs/*/boots/*/serial.log 2>/dev/null | tail -1) 2>/dev/null; then echo "$k: networkd not active in the check guest; stopping"; break; fi
  for m in nofile file; do
    echo "$(date -u +%T) $k: $m"
    guest $k $m
  done
done
echo "$(date -u +%T) slot4 done"
